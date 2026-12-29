package wiki

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/vfsguard"
)

type ManagedFS interface {
	ReadAll(context.Context, string) (fakesystem.Document, error)
	Inventory(context.Context, string, string, string) (fakesystem.Inventory, error)
	LeaseFence(context.Context, string) (int64, error)
	Acquire(context.Context, fakesystem.LeaseRequest) (fakesystem.LeaseResult, error)
	Release(context.Context, fakesystem.LeaseGrant) error
	Mutate(context.Context, fakesystem.Mutation) (fakesystem.Receipt, error)
	Receipt(context.Context, string) (fakesystem.Receipt, error)
}

type Service struct {
	Domain         Domain
	Filesystem     func(Actor) (ManagedFS, error)
	Guard          vfsguard.Locker
	Classifier     *Classifier
	QueryThreshold float64
}

func Allowed(role, name string) bool {
	switch name {
	case "wiki_list_categories", "wiki_get_category_index", "wiki_query_category_index", "wiki_read_source":
		return role == "inbox" || role == "outbox" || role == "retrieval"
	case "wiki_create_category_with_raw", "wiki_upsert_raw_reference", "wiki_confirm_inbox_file":
		return role == "inbox"
	case "wiki_read_artifact", "wiki_search_artifacts", "wiki_update_artifact", "wiki_request_artifact_reference", "wiki_mutation_status":
		return role == "outbox" || role == "retrieval"
	case "wiki_create_artifact":
		return role == "retrieval"
	case "wiki_delete_artifact", "wiki_remove_artifact_reference", "wiki_confirm_outbox_file":
		return role == "outbox"
	default:
		return false
	}
}

func (s *Service) Execute(ctx context.Context, actor Actor, name string, args map[string]any) (any, error) {
	if !Allowed(actor.Role(), name) {
		return nil, &DomainError{Code: "forbidden_tool", Message: "tool is not authorized for this actor"}
	}
	switch name {
	case "wiki_read_source":
		return s.ReadSource(ctx, actor, args)
	case "wiki_read_artifact":
		return s.ReadArtifact(ctx, actor, args)
	case "wiki_search_artifacts":
		return s.SearchArtifacts(ctx, actor, args)
	case "wiki_create_artifact", "wiki_update_artifact", "wiki_delete_artifact":
		return s.MutateArtifact(ctx, actor, strings.TrimSuffix(strings.TrimPrefix(name, "wiki_"), "_artifact"), args)
	case "wiki_query_category_index":
		return s.Query(ctx, actor, args)
	default:
		action := strings.TrimPrefix(name, "wiki_")
		var result any
		err := s.Domain.Call(ctx, actor, action, args, &result)
		return result, err
	}
}

func (s *Service) ReadSource(ctx context.Context, actor Actor, args map[string]any) (fakesystem.Document, error) {
	if p, ok := args["path"].(string); actor.Role() == "retrieval" && ok && strings.HasPrefix(p, "/wiki/raw/") {
		path, err := checkedPath(p)
		if err != nil || path != p {
			return fakesystem.Document{}, &DomainError{Code: "invalid_args", Message: "source path must be canonical"}
		}
		args = maps.Clone(args)
		args["path"] = strings.TrimPrefix(path, "/wiki/")
	}
	document, _, err := s.readSourceDocument(ctx, actor, args)
	return document, err
}

func (s *Service) ReadSourceBound(ctx context.Context, actor Actor, fileID, checksum string, sourceRevision int64) (fakesystem.Document, error) {
	document, source, err := s.readSourceDocument(ctx, actor, map[string]any{"file_id": fileID})
	if err != nil {
		return fakesystem.Document{}, err
	}
	if checksum == "" || sourceRevision <= 0 || source.Checksum != checksum || source.SourceRevision != sourceRevision {
		return fakesystem.Document{}, &DomainError{Code: "source_changed", Message: "source no longer matches the summary checkpoint"}
	}

	return document, nil
}

func (s *Service) readSourceDocument(ctx context.Context, actor Actor, args map[string]any) (fakesystem.Document, Source, error) {
	var source Source
	if err := s.Domain.Call(ctx, actor, "resolve_source", args, &source); err != nil {
		return fakesystem.Document{}, Source{}, err
	}
	if source.Handle == "" {
		return fakesystem.Document{}, Source{}, &DomainError{Code: "not_ready", Message: "source text is not available"}
	}
	if source.Checksum == "" || source.Revision <= 0 || source.SourceRevision <= 0 {
		return fakesystem.Document{}, Source{}, &DomainError{Code: "source_unavailable", Message: "source binding is incomplete"}
	}
	fs, err := s.Filesystem(actor)
	if err != nil {
		return fakesystem.Document{}, Source{}, err
	}
	document, err := fs.ReadAll(ctx, source.Handle)
	if err != nil {
		return fakesystem.Document{}, Source{}, err
	}
	if document.Handle != source.Handle || document.Revision != source.Revision || document.Checksum != source.Checksum {
		return fakesystem.Document{}, Source{}, &DomainError{Code: "source_changed", Message: "source content changed during read"}
	}
	var current Source
	if err = s.Domain.Call(ctx, actor, "resolve_source", map[string]any{"file_id": source.ID}, &current); err != nil {
		return fakesystem.Document{}, Source{}, err
	}
	if current.ID != source.ID || current.Handle != source.Handle || current.Revision != source.Revision || current.Checksum != source.Checksum || current.SourceRevision != source.SourceRevision {
		return fakesystem.Document{}, Source{}, &DomainError{Code: "source_changed", Message: "source identity changed during read"}
	}

	return document, current, nil
}

func (s *Service) ReadArtifact(ctx context.Context, actor Actor, args map[string]any) (any, error) {
	var artifact Artifact
	if err := s.Domain.Call(ctx, actor, "resolve_artifact", args, &artifact); err != nil {
		return nil, err
	}
	fs, err := s.Filesystem(actor)
	if err != nil {
		return nil, err
	}
	document, err := fs.ReadAll(ctx, artifact.Handle)
	if err != nil {
		return nil, err
	}
	if document.Revision != artifact.Revision {
		return nil, &DomainError{Code: "recovery_pending", Message: "artifact projection is catching up with authoritative storage; retry after reconciliation"}
	}
	return map[string]any{"artifact_id": artifact.ID, "document": document}, nil
}

// ArtifactSearchResult is produced only by the managed artifact inventory path.
type ArtifactSearchEntry struct {
	ArtifactID string `json:"artifact_id"`
	Path       string `json:"path"`
	Revision   int64  `json:"revision"`
	Checksum   string `json:"checksum"`
}
type ArtifactSearchResult struct {
	Entries           []ArtifactSearchEntry `json:"entries"`
	InventoryRevision int64                 `json:"inventory_revision"`
	ExaminedCount     int64                 `json:"examined_count"`
	TotalCount        int64                 `json:"total_count"`
	IsComplete        bool                  `json:"is_complete"`
	NextCursor        *string               `json:"next_cursor"`
}

func (s *Service) SearchArtifacts(ctx context.Context, actor Actor, args map[string]any) (any, error) {
	var categories Categories
	if err := s.Domain.Call(ctx, actor, "list_categories", map[string]any{}, &categories); err != nil {
		return nil, err
	}
	fs, err := s.Filesystem(actor)
	if err != nil {
		return nil, err
	}
	query, _ := args["query"].(string)
	cursor, _ := args["cursor"].(string)
	page, err := fs.Inventory(ctx, "artifact", query, cursor)
	if err != nil {
		return nil, err
	}
	entries := []ArtifactSearchEntry{}
	for _, entry := range page.Entries {
		var artifact Artifact
		if err := s.Domain.Call(ctx, actor, "resolve_artifact", map[string]any{"ffs_handle": entry.Handle}, &artifact); err != nil {
			return nil, err
		}
		entries = append(entries, ArtifactSearchEntry{ArtifactID: artifact.ID, Path: entry.Path, Revision: entry.Revision, Checksum: entry.Checksum})
	}
	return ArtifactSearchResult{Entries: entries, InventoryRevision: page.Revision, ExaminedCount: page.ExaminedCount, TotalCount: page.TotalCount, IsComplete: page.IsComplete, NextCursor: page.NextCursor}, nil
}

func (s *Service) Query(ctx context.Context, actor Actor, args map[string]any) (any, error) {
	categoryID, _ := args["category_id"].(string)
	question, _ := args["query"].(string)
	indexArgs := map[string]any{"category_id": categoryID, "all": true}
	if value, ok := args["type"]; ok {
		indexArgs["type"] = value
	}
	if value, ok := args["catalog_revision"]; ok {
		indexArgs["catalog_revision"] = value
	}
	var index Index
	if err := s.Domain.Call(ctx, actor, "get_category_index", indexArgs, &index); err != nil {
		return nil, err
	}
	if !index.IsComplete {
		return nil, &DomainError{Code: "catalog_incomplete", Message: "complete deterministic index required before query"}
	}
	var categories Categories
	if err := s.Domain.Call(ctx, actor, "list_categories", map[string]any{}, &categories); err != nil {
		return nil, err
	}
	var category Category
	for _, candidate := range categories.Categories {
		if candidate.ID == categoryID {
			category = candidate
			break
		}
	}
	if category.ID == "" {
		return nil, &DomainError{Code: "not_found", Message: "category not found"}
	}
	if s.Classifier == nil {
		return nil, &DomainError{Code: "not_configured", Message: "Decisions classifier not configured"}
	}
	result, err := s.Classifier.Query(ctx, actor, index, category, question, s.QueryThreshold)
	if err != nil {
		return nil, err
	}
	var current Index
	delete(indexArgs, "catalog_revision")
	if err = s.Domain.Call(ctx, actor, "get_category_index", indexArgs, &current); err != nil {
		return nil, err
	}
	active := map[string]bool{}
	for _, entry := range current.Entries {
		active[entry.ID] = true
	}
	filtered := result.Entries[:0]
	for _, entry := range result.Entries {
		if active[entry.ID] {
			filtered = append(filtered, entry)
		}
	}
	result.Entries = filtered
	if current.Revision != index.Revision {
		result.IsComplete = false
		result.Errors = append(result.Errors, "catalog_revision_changed")
	}
	return result, nil
}

type artifactIntent struct {
	MutationID       string `json:"mutation_id"`
	Status           string `json:"status"`
	ArtifactID       string `json:"artifact_id"`
	LeaseRequestID   string `json:"lease_request_id"`
	ExpectedFence    int64  `json:"expected_fence"`
	Handle           string `json:"ffs_handle"`
	Path             string `json:"path"`
	Holder           string `json:"holder"`
	ExpectedRevision int64  `json:"expected_revision"`
}

func (s *Service) MutateArtifact(ctx context.Context, actor Actor, operation string, args map[string]any) (any, error) {
	mutationID, _ := args["mutation_id"].(string)
	if mutationID == "" {
		return nil, &DomainError{Code: "invalid_request", Message: "mutation_id required"}
	}
	content, validContent := args["content"].(string)
	if (operation == "create" || operation == "update") && !validContent {
		return nil, &DomainError{Code: "invalid_request", Message: "content must be a string"}
	}
	artifactID, _ := args["artifact_id"].(string)
	targetPath, _ := args["path"].(string)
	revision, validRevision := integer(args["expected_revision"])
	if operation != "create" && (!validRevision || revision <= 0 || artifactID == "") {
		return nil, &DomainError{Code: "invalid_request", Message: "artifact identity and expected_revision required"}
	}
	if operation == "create" {
		if p, err := fakesystem.ManagedPath(targetPath); err != nil || !strings.HasPrefix(p, "artifacts/") {
			return nil, &DomainError{Code: "invalid_request", Message: "artifact path must be under artifacts/"}
		}
	}
	if operation == "delete" {
		content = ""
	}
	semantic := map[string]any{"operation": operation, "artifact_id": artifactID, "path": targetPath, "expected_revision": revision, "content": content}
	encoded, _ := json.Marshal(semantic)
	digest := sha256.Sum256(encoded)
	fs, err := s.Filesystem(actor)
	if err != nil {
		return nil, err
	}
	resource := "path:" + targetPath
	fence := int64(0)
	if operation != "create" {
		var artifact Artifact
		if err = s.Domain.Call(ctx, actor, "resolve_artifact", map[string]any{"artifact_id": artifactID}, &artifact); err == nil {
			resource = "handle:" + artifact.Handle
		} else if ErrorCode(err) != "not_found" {
			return nil, err
		}
	}
	if resource != "path:" {
		fence, err = fs.LeaseFence(ctx, resource)
		if err != nil && fakesystem.ManagedCode(err) != "not_found" && fakesystem.ManagedCode(err) != "already_exists" {
			return nil, err
		}
	}
	contentChecksum := sha256.Sum256([]byte(content))
	registration := map[string]any{"expected_checksum": hex.EncodeToString(contentChecksum[:]), "mutation_id": mutationID, "operation": operation, "artifact_id": artifactID, "path": targetPath, "expected_revision": revision, "payload_hash": hex.EncodeToString(digest[:]), "expected_fence": fence}
	if operation == "delete" {
		delete(registration, "expected_checksum")
	}
	var intent artifactIntent
	if err = s.Domain.Call(ctx, actor, "register_artifact_mutation", registration, &intent); err != nil {
		return nil, err
	}
	project := func() (any, error) {
		var result any
		err := s.Domain.Call(ctx, actor, "project_artifact", map[string]any{"mutation_id": mutationID}, &result)
		return result, err
	}
	if intent.Status == "applied" {
		return project()
	}
	if receipt, receiptErr := fs.Receipt(ctx, mutationID); receiptErr == nil {
		if receipt.ID != mutationID {
			return nil, errors.New("wiki: invalid receipt")
		}
		return project()
	} else if fakesystem.ManagedCode(receiptErr) != "not_found" {
		return nil, receiptErr
	}
	mutation := fakesystem.Mutation{ID: mutationID, Operation: operation, Kind: "artifact", Handle: intent.Handle, ExpectedRevision: revision, Content: content}
	resource = "handle:" + intent.Handle
	if operation == "create" {
		mutation.Path = intent.Path
		mutation.ExpectedRevision = 0
		resource = "path:" + intent.Path
	}
	priority := "retrieval"
	operationID := actor.TurnID
	if actor.Role() == "outbox" {
		priority = "outbox"
		operationID = actor.OperationID
	}
	request := fakesystem.LeaseRequest{RequestID: intent.LeaseRequestID, ExpectedFence: intent.ExpectedFence, Resource: resource, Holder: intent.Holder, OperationID: operationID, Priority: priority, TTLSeconds: 30}
	for renewal := 0; ; {
		lease, err := fs.Acquire(ctx, request)
		if err != nil {
			if fakesystem.ManagedCode(err) != "lease_lost" || renewal >= 1 {
				return nil, err
			}
			if _, receiptErr := fs.Receipt(ctx, mutationID); receiptErr == nil {
				return project()
			} else if fakesystem.ManagedCode(receiptErr) != "not_found" {
				return nil, receiptErr
			}
			if operation != "create" {
				current, readErr := fs.ReadAll(ctx, intent.Handle)
				if readErr != nil {
					return nil, readErr
				}
				if current.Handle != intent.Handle || current.Revision != revision {
					return nil, &DomainError{Code: "revision_conflict", Message: "reread and reevaluate artifact; expired grant cannot replay stale content"}
				}
			}
			currentFence, fenceErr := fs.LeaseFence(ctx, resource)
			if fenceErr != nil {
				return nil, fenceErr
			}
			registration["expected_fence"] = currentFence
			registration["renew_lease"] = true
			if err = s.Domain.Call(ctx, actor, "register_artifact_mutation", registration, &intent); err != nil {
				return nil, err
			}
			request.RequestID = intent.LeaseRequestID
			request.ExpectedFence = intent.ExpectedFence
			request.Holder = intent.Holder
			renewal++
			continue
		}
		if lease.Status == "granted" && lease.Grant != nil {
			mutation.Grant = *lease.Grant
			break
		}
		if lease.Status != "queued" {
			return nil, errors.New("wiki: invalid lease response")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	defer func() {
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = fs.Release(releaseCtx, mutation.Grant)
	}()
	if _, err = s.mutateContent(ctx, actor, fs, mutation); err != nil {
		return nil, err
	}
	return project()
}

func (s *Service) mutateContent(ctx context.Context, actor Actor, fs ManagedFS, mutation fakesystem.Mutation) (fakesystem.Receipt, error) {
	if s.Guard == nil {
		return fs.Mutate(ctx, mutation)
	}
	var receipt fakesystem.Receipt
	err := s.Guard.Shared(ctx, actor.ProjectID, actor.WorkspaceID, func(ctx context.Context) error {
		var inner error
		receipt, inner = fs.Mutate(ctx, mutation)
		return inner
	})
	return receipt, err
}

func integer(value any) (int64, bool) {
	switch typed := value.(type) {
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	case float64:
		result := int64(typed)
		return result, float64(result) == typed
	case json.Number:
		result, err := typed.Int64()
		return result, err == nil
	}
	return 0, false
}

func NewMutationID() string { return usage.ID("wmut_") }
