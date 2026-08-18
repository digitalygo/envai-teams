package fakesystem

import (
	"bufio"
	"context"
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

// Commands exposed by the fake-filesystem-for-agents command endpoint
// (POST {base}/v1/filesystem/commands/{command}).
const (
	commandLS              = "ls"
	commandReadFile        = "read_file"
	commandWriteFile       = "write_file"
	commandMkdir           = "mkdir"
	commandGetFileMetadata = "get_file_metadata"
)

// envelope is the command response format of the fake filesystem service.
// Command-level errors arrive as HTTP 200 with an error text inside
// Response; HTTP 400/500 are transport or infrastructure failures only.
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

// NewRemote returns a Remote bound to workspaceID and cfg. The HTTP
// timeout comes from cfg.HTTPTimeout; zero disables it.
func NewRemote(workspaceID string, cfg Config) *Remote {
	return &Remote{
		baseURL:     strings.TrimRight(cfg.APIURL, "/"),
		workspaceID: workspaceID,
		client:      &http.Client{Timeout: cfg.HTTPTimeout},
	}
}

// WorkspaceID returns the workspace the adapter is bound to.
func (r *Remote) WorkspaceID() string {
	return r.workspaceID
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

// mapPath validates a canonical path and prefixes it with the workspace
// scope. The returned normalized path matches what Memory reports; the VFS
// path is what the service sees.
func (r *Remote) mapPath(p string) (np, vfsPath string, err error) {
	np, err = normalizePath(p)
	if err != nil {
		return "", "", err
	}
	ws := r.workspaceID
	if ws == "" || strings.ContainsAny(ws, "/\\") || ws == "." || ws == ".." {
		return "", "", fmt.Errorf("%w: workspace id %q is not a valid path segment", ErrInvalidPath, ws)
	}
	// path.Join also handles the canonical root "/" without a trailing
	// slash: /workspaces/{ws}/ + "/" would be ambiguous to the service.
	return np, path.Join("/workspaces/"+ws, np), nil
}

// mkdirAll creates vfsDir and its missing ancestors with mkdir
// (parents:true), as write_file does not create parent directories. It is
// called with a vfsDir that is always under /workspaces/{workspaceID}
// when mapPath prefixes a canonical root, so creating the workspace root
// (and, via parents:true, its /workspaces ancestor) is never a
// cross-workspace leak. The call is idempotent and silently succeeds when
// the directory already exists. Only the VFS root "/" is skipped, as it
// always exists.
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

// vfsMetadata is the parsed get_file_metadata response.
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

// doCommand posts body to the command endpoint and decodes the envelope.
// It fails with a descriptive error when the base URL is not configured,
// when the call itself fails, or when the service returns a non-200 status
// (transport or infrastructure, never a filesystem semantic).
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

// readLimited reads at most limit bytes from br, used to capture a snippet
// of a non-200 response body for error reporting.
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

// checkVFSResponse classifies a command response that may carry a VFS
// error. Command-level errors come back as HTTP 200 with an error text in
// the documented formats (for example "read_file: /x: No such file or
// directory", "write_file: '/x': Is a directory"). Known patterns map to
// the package sentinels; other texts in the "<command>:" error format yield
// a descriptive error that keeps the VFS text. It returns nil when the
// text is not an error.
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

// Metadata field regexes for the get_file_metadata response block. The
// real VFS emits a line-broken block in which Size and Type can share a
// single physical line separated by whitespace (for example
// "  Size: 12\t Type: file"), so each field is extracted from the whole
// block by regex instead of splitting on lines.
var (
	metadataSizeRe = regexp.MustCompile(`(?i)\bSize:\s*(\d+)`)
	metadataTypeRe = regexp.MustCompile(`(?i)\bType:\s*(file|directory)\b`)
	metadataModRe  = regexp.MustCompile(`(?i)\bModified:\s*([^\n]+)`)
)

// parseMetadata parses the get_file_metadata response block. It requires
// Size (an integer) and Type (exactly file or directory), and fails when
// either is missing or invalid. Modified is parsed with parseModified and
// defaults to the zero time when absent or unparseable.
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

// modifiedFormats are the layouts accepted for a Modified metadata value.
var modifiedFormats = []string{
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02 15:04:05",
	"2006-01-02 15:04:05 -0700",
	"2006-01-02",
}

// parseModified parses a Modified metadata value, trying common layouts
// and unix seconds. Unparseable values yield the zero time rather than an
// error: the contract does not pin a format.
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

// splitLines splits a listing response into entry names, dropping empty
// lines and the "." and ".." pseudo entries.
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

// Request payloads of the fake filesystem commands.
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
