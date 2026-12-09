package chat

import (
	"context"
	"strings"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

const directNeutralName = "protected.txt"

type directResolvedFile struct {
	ID   string
	Text string
}

func (c *Chat) resolveDirectTextFiles(turnCtx context.Context, turn *pii.Turn, manifest []attachments.Manifest, inputID string, identity auth.Identity, claim *completions.Claim) ([]directResolvedFile, error) {
	scope := pii.Scope{ProjectID: c.projectID, WorkspaceID: c.workspaceID, ChatID: c.chatID}
	if claim == nil || claim.Replayed || claim.ProjectID != scope.ProjectID || identity.ProjectID != scope.ProjectID || claim.APIKeyID != identity.KeyID || turn.Scope() != scope || turn.Claim() != (pii.Claim{TurnID: claim.TurnID, APIKeyID: claim.APIKeyID, Token: claim.Token, Fence: claim.Fence}) {
		return nil, ErrDirectTextInvalid
	}
	resolver := c.manager.cfg.DirectText
	if resolver == nil {
		return nil, ErrDirectTextUnavailable
	}
	files := make([]directResolvedFile, 0, len(manifest))
	for _, entry := range manifest {
		if !attachments.IsDirectTextMode(entry.Mode) {
			continue
		}
		mime := strings.TrimSpace(entry.MIME)
		if !strings.EqualFold(mime, "text/plain") && !strings.EqualFold(mime, "text/markdown") {
			return nil, ErrDirectTextInvalid
		}
		if entry.Bytes < 1 || entry.Bytes > attachments.MaxDirectTextRawBytes {
			return nil, ErrDirectTextInvalid
		}
		content, err := resolver.DirectContent(turnCtx, attachments.ContentRequest{ProjectID: identity.ProjectID, APIKeyID: identity.KeyID, WorkspaceID: c.workspaceID, ChatID: c.chatID, InputID: inputID, AttachmentID: entry.ID, Revision: entry.Revision, SHA256: entry.SHA256, Bytes: entry.Bytes, TurnID: claim.TurnID, ClaimToken: claim.Token, Fence: claim.Fence})
		if err != nil {
			return nil, err
		}
		if content.InputID != inputID || content.AttachmentID != entry.ID || content.Revision != entry.Revision || content.SHA256 != entry.SHA256 || content.Bytes != entry.Bytes || int64(len(content.Data)) != entry.Bytes || !attachments.IsDirectTextMode(content.Mode) {
			return nil, ErrDirectTextInvalid
		}
		text, err := attachments.ValidateDirectText(content.Data)
		if err != nil {
			return nil, ErrDirectTextInvalid
		}
		files = append(files, directResolvedFile{ID: entry.ID, Text: text})
	}
	return files, nil
}

func (c *Chat) protectOrderedAttachmentFiles(ctx context.Context, turn *pii.Turn, history []orchestrator.Message, manifest []attachments.Manifest, ocrFiles []attachments.OCRText, directFiles []directResolvedFile, inputID string, identity auth.Identity, claim *completions.Claim) ([]orchestrator.Message, error) {
	rawByID := make(map[string]string, len(ocrFiles)+len(directFiles))
	for _, file := range ocrFiles {
		rawByID[file.AttachmentID] = file.Text
	}
	for _, file := range directFiles {
		rawByID[file.ID] = file.Text
	}
	protectedByID := make(map[string]string)
	if attachments.HasProtectedText(manifest) {
		blocks, err := c.resolveProtectedTextBlocks(ctx, turn, manifest, inputID, identity, claim)
		if err != nil {
			return nil, err
		}
		protectedByID = blocks
	}
	var ids, names, texts []string
	for _, entry := range manifest {
		switch {
		case attachments.IsOCRTextMode(entry.Mode):
			text, ok := rawByID[entry.ID]
			if !ok {
				return nil, ErrProtectedOCRInvalid
			}
			protected, err := protectText(ctx, turn, text)
			if err != nil {
				return nil, err
			}
			ids, names, texts = append(ids, entry.ID), append(names, ocrNeutralName), append(texts, protected)
		case attachments.IsDirectTextMode(entry.Mode):
			text, ok := rawByID[entry.ID]
			if !ok {
				return nil, ErrDirectTextInvalid
			}
			protected, err := protectText(ctx, turn, text)
			if err != nil {
				return nil, err
			}
			ids, names, texts = append(ids, entry.ID), append(names, directNeutralName), append(texts, protected)
		case attachments.IsProtectedTextMode(entry.Mode):
			text, ok := protectedByID[entry.ID]
			if !ok {
				return nil, ErrProtectedTextInvalid
			}
			ids, names, texts = append(ids, entry.ID), append(names, "protected.pdf"), append(texts, text)
		case entry.Mode == "":
			continue
		default:
			return nil, ErrProtectedOCRInvalid
		}
	}
	return appendAttachmentBlocks(history, ids, names, texts)
}

func (c *Chat) resolveProtectedTextBlocks(turnCtx context.Context, turn *pii.Turn, manifest []attachments.Manifest, inputID string, identity auth.Identity, claim *completions.Claim) (map[string]string, error) {
	if !attachments.ProtectedTextEnabled() {
		return nil, ErrProtectedTextUnavailable
	}
	resolver := c.manager.cfg.ProtectedText
	if resolver == nil {
		return nil, ErrProtectedTextUnavailable
	}
	if inputID == "" || identity.ProjectID == "" || identity.KeyID == "" {
		return nil, ErrProtectedTextInvalid
	}
	if claim == nil || claim.Replayed || claim.TurnID == "" || claim.Token == "" || claim.Fence < 1 {
		return nil, ErrProtectedTextInvalid
	}
	turnClaim := turn.Claim()
	if claim.TurnID != turnClaim.TurnID || claim.Token != turnClaim.Token || claim.Fence != turnClaim.Fence || claim.APIKeyID != turnClaim.APIKeyID {
		return nil, ErrProtectedTextInvalid
	}
	if claim.ProjectID != "" && claim.ProjectID != c.projectID {
		return nil, ErrProtectedTextInvalid
	}
	var inputs []pii.FileInput
	var ids []string
	for _, entry := range manifest {
		if !attachments.IsProtectedTextMode(entry.Mode) {
			continue
		}
		mime := strings.TrimSpace(entry.MIME)
		if !strings.EqualFold(mime, "application/pdf") {
			return nil, ErrProtectedTextInvalid
		}
		content, err := resolver.ProtectedContent(turnCtx, attachments.ContentRequest{ProjectID: identity.ProjectID, APIKeyID: identity.KeyID, WorkspaceID: c.workspaceID, ChatID: c.chatID, InputID: inputID, AttachmentID: entry.ID, Revision: entry.Revision, SHA256: entry.SHA256, Bytes: entry.Bytes, TurnID: claim.TurnID, ClaimToken: claim.Token, Fence: claim.Fence})
		if err != nil {
			return nil, err
		}
		if content.InputID != inputID || content.AttachmentID != entry.ID || content.Revision != entry.Revision || content.SHA256 != entry.SHA256 || content.Bytes != entry.Bytes || len(content.Data) == 0 || int64(len(content.Data)) != entry.Bytes || !attachments.IsProtectedTextMode(content.Mode) {
			return nil, ErrProtectedTextInvalid
		}
		inputs = append(inputs, pii.FileInput{MIME: mime, Data: content.Data})
		ids = append(ids, entry.ID)
	}
	result, err := turn.Files(turnCtx, inputs, "")
	for index := range inputs {
		for inner := range inputs[index].Data {
			inputs[index].Data[inner] = 0
		}
	}
	if err != nil {
		return nil, err
	}
	blocks := make(map[string]string, len(ids))
	for index, id := range ids {
		blocks[id] = result.Files[index]
	}
	return blocks, nil
}
