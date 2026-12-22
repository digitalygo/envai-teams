package fakesystem

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	commandLS              = "ls"
	commandReadFile        = "read_file"
	commandWriteFile       = "write_file"
	commandRmFile          = "rm_file"
	commandMkdir           = "mkdir"
	commandGetFileMetadata = "get_file_metadata"
	maxMutationBodyBytes   = 4 << 20
)

type mutationWire struct {
	Kind   string `json:"kind"`
	Path   string `json:"path"`
	FileID string `json:"file_id"`
}

type envelope struct {
	Response  string `json:"response"`
	Truncated bool   `json:"truncated"`
}

// Remote is a workspace-scoped Filesystem backed by the
// fake-filesystem-for-agents http api.
//
// Every canonical path is prefixed with /workspaces/{workspaceID} before
// the call, so cross-workspace isolation is structural: a Remote instance
// can only ever address files inside its own workspace prefix. The context
// passed to its methods propagates to the http request and cancels it.
type Remote struct {
	managedWiki bool
	baseURL     string
	workspaceID string
	client      *http.Client
}

var _ Filesystem = (*Remote)(nil)

var _ MutationFilesystem = (*Remote)(nil)

func NewRemote(workspaceID string, cfg Config) *Remote {
	return &Remote{
		managedWiki: cfg.ManagedWiki,
		baseURL:     strings.TrimRight(cfg.APIURL, "/"),
		workspaceID: workspaceID,
		client:      &http.Client{Timeout: cfg.HTTPTimeout},
	}
}

func (r *Remote) WorkspaceID() string {
	return r.workspaceID
}

// EnsureWorkspace provisions the canonical workspace layout on the vfs
// api: the workspace root (the mapped "/") plus WikiDir and SkillsDir.
// The real fake-filesystem api never creates /workspaces/{id} implicitly,
// so without this a fresh workspace fails list /, wiki_ls, skill_list and
// read /MEMORY.md with "No such file or directory". Every directory is
// created with mkdir (parents:true), which is idempotent: a layout that
// already exists yields no error and no state change.
func (r *Remote) EnsureWorkspace(ctx context.Context) error {
	_, vfsRoot, err := r.mapPath("/")
	if err != nil {
		return err
	}
	directories := []string{vfsRoot}
	if !r.managedWiki {
		directories = append(directories, path.Join(vfsRoot, WikiDir))
	}
	directories = append(directories, path.Join(vfsRoot, SkillsDir), path.Join(vfsRoot, ArtifactDir))
	for _, dir := range directories {
		if err := r.mkdirAll(ctx, dir); err != nil {
			return err
		}
	}
	return nil
}

// Read returns the content of the file at p via the read_file command.
// The service returns the first 1000 lines of a file; that truncation is
// a property of the backing store and is reported as-is. It maps the
// documented VFS error texts to the package sentinels.
func (r *Remote) Read(ctx context.Context, p string) ([]byte, error) {
	_, vfsPath, err := r.mapPath(p)
	if err != nil {
		return nil, err
	}
	env, err := r.doCommand(ctx, commandReadFile, vfsReadRequest{Path: vfsPath})
	if err != nil {
		return nil, err
	}
	if err := checkVFSResponse(commandReadFile, env.Response); err != nil {
		return nil, err
	}
	return []byte(env.Response), nil
}

// Write creates or overwrites the file at p. Parent directories are
// created first with mkdir (parents:true) because write_file never creates
// them, then the file is written with overwrite:true.
func (r *Remote) Write(ctx context.Context, p string, data []byte) error {
	_, _, err := r.write(ctx, p, data, false)
	return err
}

func (r *Remote) WriteWithReceipt(ctx context.Context, p string, data []byte) (MutationReceipt, bool, error) {
	return r.write(ctx, p, data, true)
}

func (r *Remote) write(ctx context.Context, p string, data []byte, wantReceipt bool) (MutationReceipt, bool, error) {
	np, vfsPath, err := r.mapPath(p)
	if err != nil {
		return MutationReceipt{}, false, err
	}
	if err := ValidateWorkspaceSkillWrite(np, data); err != nil {
		return MutationReceipt{}, false, err
	}
	if err := r.mkdirAll(ctx, path.Dir(vfsPath)); err != nil {
		return MutationReceipt{}, false, err
	}
	request := vfsWriteRequest{
		Path:        vfsPath,
		ContentText: string(data),
		Overwrite:   true,
	}
	if !wantReceipt {
		env, err := r.doCommand(ctx, commandWriteFile, request)
		if err != nil {
			return MutationReceipt{}, false, err
		}
		return MutationReceipt{}, false, checkVFSResponse(commandWriteFile, env.Response)
	}
	wire, err := r.doMutationCommand(ctx, commandWriteFile, request)
	if err != nil || wire == nil {
		return MutationReceipt{}, false, err
	}
	receipt, err := checkedMutation(wire, vfsPath, "created", "updated")
	if err != nil {
		return MutationReceipt{}, false, err
	}
	receipt.Path = np
	return receipt, true, nil
}

func (r *Remote) DeleteFile(ctx context.Context, p string) (MutationReceipt, error) {
	np, vfsPath, err := r.mapPath(p)
	if err != nil {
		return MutationReceipt{}, err
	}
	if !IsArtifactDescendant(np) || strings.ContainsAny(p, "\\\x00\r\n") {
		return MutationReceipt{}, ErrInvalidPath
	}
	wire, err := r.doMutationCommand(ctx, commandRmFile, vfsReadRequest{Path: vfsPath})
	if err != nil {
		return MutationReceipt{}, err
	}
	receipt, err := checkedMutation(wire, vfsPath, "deleted")
	if err != nil {
		return MutationReceipt{}, err
	}
	receipt.Path = np
	return receipt, nil
}

func decodeMutationEnvelope(command string, body []byte) (*mutationWire, error) {
	var fields receiptFields
	if !utf8.Valid(body) || json.Unmarshal(body, &fields) != nil || fields.hasAliases("response", "truncated", "mutation") {
		return nil, ErrInvalidMutationReceipt
	}
	var response string
	if !fields.readString("response", &response) {
		return nil, ErrInvalidMutationReceipt
	}
	if err := checkVFSResponse(command, response); err != nil {
		return nil, err
	}
	var truncated *bool
	if raw := fields["truncated"]; raw != nil && (json.Unmarshal(raw, &truncated) != nil || truncated == nil) {
		return nil, ErrInvalidMutationReceipt
	}
	mutation := fields["mutation"]
	if mutation == nil {
		return nil, nil
	}
	if response != "" || (truncated != nil && *truncated) {
		return nil, ErrInvalidMutationReceipt
	}

	var receipt receiptFields
	var wire mutationWire
	if json.Unmarshal(mutation, &receipt) != nil || receipt.hasAliases("kind", "path", "file_id") ||
		!receipt.readString("kind", &wire.Kind) || !receipt.readString("path", &wire.Path) || !receipt.readString("file_id", &wire.FileID) {
		return nil, ErrInvalidMutationReceipt
	}
	return &wire, nil
}

type receiptFields map[string]json.RawMessage

func (fields *receiptFields) UnmarshalJSON(body []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	if opening, err := decoder.Token(); err != nil || opening != json.Delim('{') {
		return ErrInvalidMutationReceipt
	}
	result := make(receiptFields)
	for decoder.More() {
		keyToken, err := decoder.Token()
		key, ok := keyToken.(string)
		if err != nil || !ok || result[key] != nil {
			return ErrInvalidMutationReceipt
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return err
		}
		result[key] = value
	}
	*fields = result
	return nil
}

func (fields receiptFields) hasAliases(keys ...string) bool {
	for key := range fields {
		for _, exact := range keys {
			if key != exact && strings.EqualFold(key, exact) {
				return true
			}
		}
	}
	return false
}

func (fields receiptFields) readString(key string, target *string) bool {
	raw := fields[key]
	return len(raw) != 0 && raw[0] == '"' && json.Unmarshal(raw, target) == nil
}

func checkedMutation(wire *mutationWire, expectedPath string, kinds ...string) (MutationReceipt, error) {
	if wire == nil || wire.Path != expectedPath || !ValidFileIdentity(wire.FileID) {
		return MutationReceipt{}, fmt.Errorf("fakesystem: mutation: %w", ErrInvalidMutationReceipt)
	}
	allowed := false
	for _, kind := range kinds {
		if wire.Kind == kind {
			allowed = true
		}
	}
	if !allowed {
		return MutationReceipt{}, fmt.Errorf("fakesystem: mutation: %w", ErrInvalidMutationReceipt)
	}
	return MutationReceipt{Kind: wire.Kind, Path: wire.Path, FileID: wire.FileID}, nil
}

// List returns the entries of the directory at dir, sorted by name. Each
// name reported by ls is resolved with get_file_metadata so entries carry
// IsDir and Size. A missing directory maps to ErrNotFound, a path that is
// a file to ErrNotADirectory.
func (r *Remote) List(ctx context.Context, dir string) ([]Entry, error) {
	_, vfsPath, err := r.mapPath(dir)
	if err != nil {
		return nil, err
	}
	env, err := r.doCommand(ctx, commandLS, vfsReadRequest{Path: vfsPath})
	if err != nil {
		return nil, err
	}
	if err := checkVFSResponse(commandLS, env.Response); err != nil {
		return nil, err
	}
	names := splitLines(env.Response)
	entries := make([]Entry, 0, len(names))
	for _, name := range names {
		if IsManagedNamespace(path.Join(dir, name)) {
			continue
		}
		meta, err := r.getMetadata(ctx, path.Join(vfsPath, name))
		if err != nil {
			return nil, err
		}
		entries = append(entries, Entry{Name: name, IsDir: meta.IsDir, Size: meta.Size})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
	return entries, nil
}

// Stat returns information about the file or directory at p, parsed from
// the get_file_metadata response block (lines "Size:", "Type:" and
// "Modified:"). A missing path maps to ErrNotFound.
func (r *Remote) Stat(ctx context.Context, p string) (FileInfo, error) {
	np, vfsPath, err := r.mapPath(p)
	if err != nil {
		return FileInfo{}, err
	}
	meta, err := r.getMetadata(ctx, vfsPath)
	if err != nil {
		return FileInfo{}, err
	}
	return FileInfo{Path: np, Size: meta.Size, ModifiedAt: meta.ModifiedAt, IsDir: meta.IsDir}, nil
}

func (r *Remote) mapPath(p string) (np, vfsPath string, err error) {
	np, err = normalizePath(p)
	if err == nil && IsManagedNamespace(np) {
		return "", "", ErrReadOnly
	}
	if err != nil {
		return "", "", err
	}
	ws := r.workspaceID
	if ws == "" || strings.ContainsAny(ws, "/\\") || ws == "." || ws == ".." {
		return "", "", fmt.Errorf("%w: workspace id %q is not a valid path segment", ErrInvalidPath, ws)
	}
	return np, path.Join("/workspaces/"+ws, np), nil
}

func (r *Remote) mkdirAll(ctx context.Context, vfsDir string) error {
	if vfsDir == "/" {
		return nil
	}
	env, err := r.doCommand(ctx, commandMkdir, vfsMkdirRequest{Path: vfsDir, Parents: true})
	if err != nil {
		return err
	}
	return checkVFSResponse(commandMkdir, env.Response)
}

type vfsMetadata struct {
	Size       int64
	IsDir      bool
	ModifiedAt time.Time
}

func (r *Remote) getMetadata(ctx context.Context, vfsPath string) (vfsMetadata, error) {
	env, err := r.doCommand(ctx, commandGetFileMetadata, vfsReadRequest{Path: vfsPath})
	if err != nil {
		return vfsMetadata{}, err
	}
	if err := checkVFSResponse(commandGetFileMetadata, env.Response); err != nil {
		return vfsMetadata{}, err
	}
	return parseMetadata(commandGetFileMetadata, env.Response)
}

func (r *Remote) doCommand(ctx context.Context, command string, request any) (envelope, error) {
	var env envelope
	body, err := r.commandBody(ctx, command, request)
	if err != nil {
		return env, err
	}
	defer func() { _ = body.Close() }()
	if err := json.NewDecoder(body).Decode(&env); err != nil {
		return env, fmt.Errorf("fakesystem: %s: decode response: %w", command, err)
	}
	return env, nil
}

func (r *Remote) doMutationCommand(ctx context.Context, command string, request any) (*mutationWire, error) {
	body, err := r.commandBody(ctx, command, request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = body.Close() }()
	data, err := io.ReadAll(io.LimitReader(body, maxMutationBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("fakesystem: %s: read response: %w", command, err)
	}
	if len(data) > maxMutationBodyBytes {
		return nil, fmt.Errorf("fakesystem: %s: response exceeds %d bytes: %w", command, maxMutationBodyBytes, ErrInvalidMutationReceipt)
	}
	return decodeMutationEnvelope(command, data)
}

func (r *Remote) commandBody(ctx context.Context, command string, request any) (io.ReadCloser, error) {
	if r.baseURL == "" {
		return nil, fmt.Errorf("fakesystem: %s: FAKESYSTEM_API_URL is not configured", command)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var sb strings.Builder
	if err := json.NewEncoder(&sb).Encode(request); err != nil {
		return nil, fmt.Errorf("fakesystem: %s: encode request: %w", command, err)
	}
	url := r.baseURL + "/v1/filesystem/commands/" + command
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(sb.String()))
	if err != nil {
		return nil, fmt.Errorf("fakesystem: %s: build request: %w", command, err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fakesystem: %s: vfs call failed: %w", command, err)
	}
	if resp.StatusCode != http.StatusOK {
		defer func() { _ = resp.Body.Close() }()
		snippet := strings.TrimSpace(readLimited(bufio.NewReader(resp.Body), 200))
		if snippet != "" {
			return nil, fmt.Errorf("fakesystem: %s: vfs transport error: HTTP %d: %s", command, resp.StatusCode, snippet)
		}
		return nil, fmt.Errorf("fakesystem: %s: vfs transport error: HTTP %d", command, resp.StatusCode)
	}
	return resp.Body, nil
}

func readLimited(br *bufio.Reader, limit int) string {
	var sb strings.Builder
	buf := make([]byte, 1024)
	for total := 0; total < limit; {
		want := limit - total
		if want > len(buf) {
			want = len(buf)
		}
		n, err := br.Read(buf[:want])
		if n > 0 {
			sb.Write(buf[:n])
			total += n
		}
		if err != nil {
			break
		}
	}
	return sb.String()
}

func checkVFSResponse(command, text string) error {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil
	}
	lower := strings.ToLower(trimmed)
	switch {
	case strings.Contains(lower, "no such file or directory"):
		return ErrNotFound
	case strings.Contains(lower, "is a directory"), strings.Contains(lower, "not a directory"):
		return ErrNotADirectory
	case strings.Contains(lower, "invalid path"):
		return ErrInvalidPath
	case strings.HasPrefix(lower, strings.ToLower(command)+":"):
		return fmt.Errorf("fakesystem: %s: %s", command, trimmed)
	default:
		return nil
	}
}

var (
	metadataSizeRe = regexp.MustCompile(`(?i)\bSize:\s*(\d+)`)
	metadataTypeRe = regexp.MustCompile(`(?i)\bType:\s*(file|directory)\b`)
	metadataModRe  = regexp.MustCompile(`(?i)\bModified:\s*([^\n]+)`)
)

func parseMetadata(command, text string) (vfsMetadata, error) {
	var meta vfsMetadata

	m := metadataSizeRe.FindStringSubmatch(text)
	if m == nil {
		return vfsMetadata{}, fmt.Errorf("fakesystem: %s: metadata block missing Size: %q", command, text)
	}
	n, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return vfsMetadata{}, fmt.Errorf("fakesystem: %s: invalid Size %q: %w", command, m[1], err)
	}
	meta.Size = n

	m = metadataTypeRe.FindStringSubmatch(text)
	if m == nil {
		return vfsMetadata{}, fmt.Errorf("fakesystem: %s: metadata block invalid or missing Type: %q", command, text)
	}
	meta.IsDir = strings.EqualFold(m[1], "directory")

	if m := metadataModRe.FindStringSubmatch(text); m != nil {
		meta.ModifiedAt = parseModified(strings.TrimSpace(m[1]))
	}
	return meta, nil
}

var modifiedFormats = []string{
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02 15:04:05",
	"2006-01-02 15:04:05 -0700",
	"2006-01-02",
}

func parseModified(s string) time.Time {
	for _, f := range modifiedFormats {
		if t, err := time.Parse(f, s); err == nil {
			return t
		}
	}
	if sec, err := strconv.ParseInt(s, 10, 64); err == nil {
		return time.Unix(sec, 0)
	}
	return time.Time{}
}

func splitLines(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && line != "." && line != ".." {
			out = append(out, line)
		}
	}
	return out
}

type vfsReadRequest struct {
	Path string `json:"path"`
}

type vfsWriteRequest struct {
	Path        string `json:"path"`
	ContentText string `json:"content_text"`
	Overwrite   bool   `json:"overwrite"`
}

type vfsMkdirRequest struct {
	Path    string `json:"path"`
	Parents bool   `json:"parents"`
}
