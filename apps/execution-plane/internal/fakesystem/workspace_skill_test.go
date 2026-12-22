package fakesystem

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestWorkspaceSkillWriteRequiresLiteralNonblankDescription(t *testing.T) {
	for name, content := range map[string]string{
		"missing frontmatter":   "# plain body",
		"open frontmatter":      "---\ndescription: guide\n",
		"no description":        "---\nname: example\n---",
		"unicode blank":         "---\ndescription: \"\\u00a0\\u200b\\u2003\\uFEFF\"\n---",
		"invalid UTF-8":         "---\ndescription: guide\n---\n\xff",
		"NUL character":         "---\ndescription: guide\n---\n\x00",
		"null value":            "---\ndescription: null\n---",
		"numeric value":         "---\ndescription: 123\n---",
		"boolean value":         "---\ndescription: true\n---",
		"sequence value":        "---\ndescription: [a, b]\n---",
		"duplicate description": "---\ndescription: first\ndescription: second\n---",
		"alias":                 "---\nname: &subject guide\ndescription: *subject\n---",
		"tag":                   "---\ndescription: !custom guide\n---",
		"overlong header":       "---\ndescription: " + strings.Repeat("x", 8192) + "\n---",
	} {
		t.Run(name, func(t *testing.T) {
			for _, target := range []string{"/skills/review.md", "/skills/review/SKILL.md", "/skills//review/SKILL.md/"} {
				if err := ValidateWorkspaceSkillWrite(target, []byte(content)); !errors.Is(err, ErrSkillDescriptionRequired) {
					t.Errorf("ValidateWorkspaceSkillWrite(%s) = %v, want required description", target, err)
				}
			}
		})
	}

	for _, content := range []string{
		"\xef\xbb\xbf---\r\nname: review\r\ndescription: >-\r\n  Verify releases\r\n  after building\r\n---\r\nfull workspace procedure",
		"---\ndescription: \"审阅修改 🔎\"\n---",
		"---\ndescription: |-\n  Read this\n  ---\n  and this.\n---",
	} {
		if err := ValidateWorkspaceSkillWrite("/skills/review/SKILL.md", []byte(content)); err != nil {
			t.Errorf("valid metadata rejected: %v", err)
		}
	}

	for _, target := range []string{"/skills/review/references.md", "/skills/review/subdir/SKILL.md", "/artifact/review/SKILL.md", "/MEMORY.md"} {
		if err := ValidateWorkspaceSkillWrite(target, []byte("plain content")); err != nil {
			t.Errorf("unrelated write %s rejected: %v", target, err)
		}
	}
}

func TestRemoteSkillWritesRejectBeforeTheFilesystemRequest(t *testing.T) {
	remote := NewRemote("wsp_test", Config{})
	ctx := context.Background()
	target := "/skills/review/SKILL.md"
	if err := remote.Write(ctx, target, []byte("# No description")); !errors.Is(err, ErrSkillDescriptionRequired) {
		t.Fatalf("remote write = %v, expected validation before I/O", err)
	}
	if _, mutated, err := remote.WriteWithReceipt(ctx, target, []byte("# Still no description")); mutated || !errors.Is(err, ErrSkillDescriptionRequired) {
		t.Fatalf("remote write with receipt = (%t, %v), expected validation before I/O", mutated, err)
	}
}
