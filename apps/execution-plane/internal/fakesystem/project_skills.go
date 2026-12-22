package fakesystem

import (
	"context"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
	"time"
)

var ErrInvalidProjectSkill = errors.New("fakesystem: invalid project skill")

type ProjectSkill struct {
	Description string
	Name        string
	Content     []byte
	UpdatedAt   time.Time
}

type ProjectSkillsFilesystem struct {
	base    Filesystem
	skills  map[string]ProjectSkill
	names   []string
	updated time.Time
}

func reservedProjectSkillName(name string) bool {
	switch name {
	case "filesystem", "read_wiki", "read_skills", "memory", "execute", "server_tools", "write_wiki", "create_skills":
		return true
	default:
		return false
	}
}

func NewProjectSkillsFilesystem(base Filesystem, skills []ProjectSkill) (*ProjectSkillsFilesystem, error) {
	filesystem := &ProjectSkillsFilesystem{
		base:   base,
		skills: make(map[string]ProjectSkill, len(skills)),
		names:  make([]string, 0, len(skills)),
	}
	for _, skill := range skills {
		if !validProjectSkillName(skill.Name) {
			return nil, fmt.Errorf("%w: invalid name %q", ErrInvalidProjectSkill, skill.Name)
		}
		if reservedProjectSkillName(skill.Name) {
			return nil, fmt.Errorf("%w: reserved name %q", ErrInvalidProjectSkill, skill.Name)
		}
		if _, duplicate := filesystem.skills[skill.Name]; duplicate {
			return nil, fmt.Errorf("%w: duplicate name %q", ErrInvalidProjectSkill, skill.Name)
		}
		skill.Content = cloneBytes(skill.Content)
		filesystem.skills[skill.Name] = skill
		filesystem.names = append(filesystem.names, skill.Name)
		if skill.UpdatedAt.After(filesystem.updated) {
			filesystem.updated = skill.UpdatedAt
		}
	}
	sort.Strings(filesystem.names)
	return filesystem, nil
}

func validProjectSkillName(name string) bool {
	if len(name) == 0 || len(name) > 64 || name[0] < 'a' || name[0] > 'z' {
		return false
	}
	for i := 1; i < len(name); i++ {
		c := name[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

func (f *ProjectSkillsFilesystem) Read(ctx context.Context, p string) ([]byte, error) {
	normalized, err := normalizePath(p)
	if err != nil {
		return nil, err
	}
	if skill, found, descendant := f.projectSkillPath(normalized); found {
		return cloneBytes(skill.Content), nil
	} else if descendant {
		return nil, ErrNotADirectory
	}
	if len(f.skills) > 0 && (normalized == SkillsDir || normalized == "/" && f.base == nil) {
		return nil, ErrNotADirectory
	}
	if f.base == nil {
		return nil, ErrNotFound
	}
	return f.base.Read(ctx, normalized)
}

func (f *ProjectSkillsFilesystem) Write(ctx context.Context, p string, data []byte) error {
	normalized, err := normalizePath(p)
	if err != nil {
		return err
	}
	if f.protectedProjectPath(normalized) {
		return ErrReadOnly
	}
	if f.base == nil {
		return ErrNotFound
	}
	return f.base.Write(ctx, normalized, data)
}

func (f *ProjectSkillsFilesystem) WriteWithReceipt(ctx context.Context, p string, data []byte) (MutationReceipt, bool, error) {
	normalized, err := normalizePath(p)
	if err != nil {
		return MutationReceipt{}, false, err
	}
	if f.protectedProjectPath(normalized) {
		return MutationReceipt{}, false, ErrReadOnly
	}
	if f.base == nil {
		return MutationReceipt{}, false, ErrNotFound
	}
	mutating, ok := f.base.(MutationFilesystem)
	if !ok {
		if err := f.base.Write(ctx, normalized, data); err != nil {
			return MutationReceipt{}, false, err
		}
		return MutationReceipt{}, false, nil
	}
	return mutating.WriteWithReceipt(ctx, normalized, data)
}

func (f *ProjectSkillsFilesystem) DeleteFile(ctx context.Context, p string) (MutationReceipt, error) {
	normalized, err := normalizePath(p)
	if err != nil {
		return MutationReceipt{}, err
	}
	if f.protectedProjectPath(normalized) {
		return MutationReceipt{}, ErrReadOnly
	}
	if f.base == nil {
		return MutationReceipt{}, ErrNotFound
	}
	mutating, ok := f.base.(MutationFilesystem)
	if !ok {
		return MutationReceipt{}, ErrMutationUnsupported
	}
	return mutating.DeleteFile(ctx, normalized)
}

func (f *ProjectSkillsFilesystem) List(ctx context.Context, dir string) ([]Entry, error) {
	normalized, err := normalizePath(dir)
	if err != nil {
		return nil, err
	}
	if normalized == SkillsDir {
		return f.listSkills(ctx)
	}
	if _, found, descendant := f.projectSkillPath(normalized); found || descendant {
		return nil, ErrNotADirectory
	}
	if normalized == "/" {
		return f.listRoot(ctx)
	}
	if f.base == nil {
		return nil, ErrNotFound
	}
	return f.base.List(ctx, normalized)
}

func (f *ProjectSkillsFilesystem) Stat(ctx context.Context, p string) (FileInfo, error) {
	normalized, err := normalizePath(p)
	if err != nil {
		return FileInfo{}, err
	}
	if skill, found, descendant := f.projectSkillPath(normalized); found {
		return FileInfo{Path: normalized, Size: int64(len(skill.Content)), ModifiedAt: skill.UpdatedAt}, nil
	} else if descendant {
		return FileInfo{}, ErrNotADirectory
	}
	if normalized == SkillsDir {
		info, statErr := f.baseStat(ctx, normalized)
		if statErr == nil {
			info.Size = 0
			info.IsDir = true
			if f.updated.After(info.ModifiedAt) {
				info.ModifiedAt = f.updated
			}
			return info, nil
		}
		if !errors.Is(statErr, ErrNotFound) {
			return FileInfo{}, statErr
		}
		return FileInfo{Path: normalized, ModifiedAt: f.updated, IsDir: true}, nil
	}
	if normalized == "/" && f.base == nil {
		return FileInfo{Path: normalized, ModifiedAt: f.updated, IsDir: true}, nil
	}
	if f.base == nil {
		return FileInfo{}, ErrNotFound
	}
	return f.base.Stat(ctx, normalized)
}

func (f *ProjectSkillsFilesystem) EnsureWorkspace(ctx context.Context) error {
	if f.base == nil {
		return nil
	}
	return f.base.EnsureWorkspace(ctx)
}

func (f *ProjectSkillsFilesystem) IsProjectSkill(name string) bool {
	_, found := f.skills[name]
	return found
}

func (f *ProjectSkillsFilesystem) listSkills(ctx context.Context) ([]Entry, error) {
	entries := make(map[string]Entry, len(f.skills))
	if f.base != nil {
		baseEntries, err := f.base.List(ctx, SkillsDir)
		if err != nil && !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrNotADirectory) {
			return nil, err
		}
		for _, entry := range baseEntries {
			entries[entry.Name] = entry
		}
	}
	for _, name := range f.names {
		skill := f.skills[name]
		entries[name] = Entry{Name: name, Size: int64(len(skill.Content))}
	}
	return sortedEntries(entries), nil
}

func (f *ProjectSkillsFilesystem) listRoot(ctx context.Context) ([]Entry, error) {
	entries := make(map[string]Entry)
	if f.base != nil {
		baseEntries, err := f.base.List(ctx, "/")
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		for _, entry := range baseEntries {
			entries[entry.Name] = entry
		}
	}
	if len(f.skills) > 0 {
		entries[strings.TrimPrefix(SkillsDir, "/")] = Entry{Name: strings.TrimPrefix(SkillsDir, "/"), IsDir: true}
	}
	return sortedEntries(entries), nil
}

func sortedEntries(entries map[string]Entry) []Entry {
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]Entry, 0, len(names))
	for _, name := range names {
		out = append(out, entries[name])
	}
	return out
}

func (f *ProjectSkillsFilesystem) baseStat(ctx context.Context, p string) (FileInfo, error) {
	if f.base == nil {
		return FileInfo{}, ErrNotFound
	}
	return f.base.Stat(ctx, p)
}

func (f *ProjectSkillsFilesystem) projectSkillPath(normalized string) (ProjectSkill, bool, bool) {
	if normalized == SkillsDir || !strings.HasPrefix(normalized, SkillsDir+"/") {
		return ProjectSkill{}, false, false
	}
	relative := strings.TrimPrefix(normalized, SkillsDir+"/")
	name, _, descendant := strings.Cut(relative, "/")
	skill, found := f.skills[name]
	if !found {
		return ProjectSkill{}, false, false
	}
	if descendant {
		return skill, false, true
	}
	return skill, true, false
}

func (f *ProjectSkillsFilesystem) protectedProjectPath(normalized string) bool {
	if len(f.skills) == 0 {
		return false
	}
	if normalized == "/" || normalized == SkillsDir {
		return true
	}
	for _, name := range f.names {
		fixedPath := path.Join(SkillsDir, name)
		if normalized == fixedPath || strings.HasPrefix(normalized, fixedPath+"/") {
			return true
		}
	}
	return false
}

var _ Filesystem = (*ProjectSkillsFilesystem)(nil)
