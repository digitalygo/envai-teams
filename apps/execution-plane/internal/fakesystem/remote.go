package fakesystem

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	commandLS              = "ls"
	commandReadFile        = "read_file"
	commandWriteFile       = "write_file"
	commandMkdir           = "mkdir"
	commandGetFileMetadata = "get_file_metadata"
)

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
	baseURL     string
	workspaceID string
	client      *http.Client
}

var _ Filesystem = (*Remote)(nil)

func NewRemote(workspaceID string, cfg Config) *Remote {
	return &Remote{
		baseURL:     strings.TrimRight(cfg.APIURL, "/"),
		workspaceID: workspaceID,
		client:      &http.Client{Timeout: cfg.HTTPTimeout},
	}
}

func (r *Remote) WorkspaceID() string {
	return r.workspaceID
}

// EnsureWorkspace provisions the canonical workspace layout on the vfs
// api: the workspace root (the mapped "/") plus WikiDir, SkillsDir, and
// ArtifactDir. The real fake-filesystem api never creates
// /workspaces/{id} implicitly, so without this a fresh workspace fails list /,
// wiki_ls, skill_list and
// read /MEMORY.md with "No such file or directory". Every directory is
// created with mkdir (parents:true), which is idempotent: a layout that
// already exists yields no error and no state change.
func (r *Remote) EnsureWorkspace(ctx context.Context) error {
	_, vfsRoot, err := r.mapPath("/")
	if err != nil {
		return err
	}
	for _, dir := range []string{
		vfsRoot,
		path.Join(vfsRoot, WikiDir),
		path.Join(vfsRoot, SkillsDir),
		path.Join(vfsRoot, ArtifactDir),
	} {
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
	_, vfsPath, err := r.mapPath(p)
	if err != nil {
		return err
	}
	if err := r.mkdirAll(ctx, path.Dir(vfsPath)); err != nil {
		return err
	}
	env, err := r.doCommand(ctx, commandWriteFile, vfsWriteRequest{
		Path:        vfsPath,
		ContentText: string(data),
		Overwrite:   true,
	})
	if err != nil {
		return err
	}
	return checkVFSResponse(commandWriteFile, env.Response)
}

// WriteBinary creates or overwrites the file at p with raw bytes, without
// applying a text/binary heuristic.
func (r *Remote) WriteBinary(ctx context.Context, p string, data []byte) error {
	_, vfsPath, err := r.mapPath(p)
	if err != nil {
		return err
	}
	if err := r.mkdirAll(ctx, path.Dir(vfsPath)); err != nil {
		return err
	}
	env, err := r.doCommand(ctx, commandWriteFile, vfsWriteBinaryRequest{
		Path:          vfsPath,
		ContentBinary: base64.StdEncoding.EncodeToString(data),
		Overwrite:     true,
	})
	if err != nil {
		return err
	}
	return checkVFSResponse(commandWriteFile, env.Response)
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

func (r *Remote) doCommand(ctx context.Context, command string, body any) (envelope, error) {
	var env envelope
	if r.baseURL == "" {
		return env, fmt.Errorf("fakesystem: %s: FAKESYSTEM_API_URL is not configured", command)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var sb strings.Builder
	if err := json.NewEncoder(&sb).Encode(body); err != nil {
		return env, fmt.Errorf("fakesystem: %s: encode request: %w", command, err)
	}
	url := r.baseURL + "/v1/filesystem/commands/" + command
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(sb.String()))
	if err != nil {
		return env, fmt.Errorf("fakesystem: %s: build request: %w", command, err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.client.Do(req)
	if err != nil {
		return env, fmt.Errorf("fakesystem: %s: vfs call failed: %w", command, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		snippet := strings.TrimSpace(readLimited(bufio.NewReader(resp.Body), 200))
		if snippet != "" {
			return env, fmt.Errorf("fakesystem: %s: vfs transport error: HTTP %d: %s", command, resp.StatusCode, snippet)
		}
		return env, fmt.Errorf("fakesystem: %s: vfs transport error: HTTP %d", command, resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return env, fmt.Errorf("fakesystem: %s: decode response: %w", command, err)
	}
	return env, nil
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

type vfsWriteBinaryRequest struct {
	Path          string `json:"path"`
	ContentBinary string `json:"content_binary,omitempty"`
	Overwrite     bool   `json:"overwrite"`
}

type vfsMkdirRequest struct {
	Path    string `json:"path"`
	Parents bool   `json:"parents"`
}
