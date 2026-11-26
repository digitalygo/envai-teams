package wiki

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/decisions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

func TestClassifierProjectsFlatReclassificationCopies(t *testing.T) {
	image := "data:image/jpeg;base64,/9j/4AAQSkZJRg=="
	catalog := Categories{Revision: 81, Categories: []Category{{ID: "category_exact", Name: "Topic " + image, Description: "Scope " + image, Revision: 9}}}
	documents := []ClassificationDocument{{FileID: "file_exact", Path: "inbox/source.md", Content: "Prefix sentinel. ![map caption](" + image + ")\n\nTranscribed text 中文. Final sentinel."}}
	originalCatalog := Categories{Revision: catalog.Revision, Categories: append([]Category(nil), catalog.Categories...)}
	originalDocuments := append([]ClassificationDocument(nil), documents...)
	wantContent := "Prefix sentinel. ![map caption]([image omitted: visual content was not analyzed])\n\nTranscribed text 中文. Final sentinel."
	calls := 0
	classifier := &Classifier{Provider: decisionsFunc(func(ctx context.Context, request decisions.Request) (decisions.Response, error) {
		calls++
		if err := request.Validate(); err != nil {
			t.Errorf("provider request is invalid: %v", err)
		}
		scope, ok := usage.FromContext(ctx)
		if !ok || scope.Purpose != "reclassification" {
			t.Errorf("scope=%+v ok=%v", scope, ok)
		}
		state := request.State.(map[string]any)
		modelCategories := state["categories"].([]Category)
		modelDocuments := state["documents"].([]ClassificationDocument)
		if len(modelCategories) != 1 || modelCategories[0].ID != "category_exact" || modelCategories[0].Name != "Topic [image omitted: visual content was not analyzed]" || modelCategories[0].Description != "Scope [image omitted: visual content was not analyzed]" {
			t.Errorf("projected categories=%+v", modelCategories)
		}
		if len(modelDocuments) != 1 || modelDocuments[0].FileID != "file_exact" || modelDocuments[0].Content != wantContent {
			t.Errorf("projected documents=%+v", modelDocuments)
		}
		question := request.Questions["file_exact"]
		criteria := question.Criteria.(map[string]string)
		if criteria["category_exact"] != "Topic [image omitted: visual content was not analyzed]: Scope [image omitted: visual content was not analyzed]" || !strings.Contains(question.Instructions, "visual contents were not analyzed") {
			t.Errorf("criteria or disclosure changed: %+v", question)
		}
		encoded, err := json.Marshal(request)
		if err != nil || strings.Contains(string(encoded), "data:image/") || strings.Contains(string(encoded), "/9j/4AAQ") {
			t.Errorf("provider state retained image data: %s error=%v", encoded, err)
		}
		return pagingChoiceResponse(request, "category_exact", "flat-final-invocation"), nil
	})}
	classified, err := classifier.Classify(context.Background(), actor("inbox"), catalog, documents, true)
	if err != nil || len(classified) != 1 || classified[0].FileID != "file_exact" || classified[0].CategoryID != "category_exact" || classified[0].CatalogRevision != 81 || classified[0].InvocationID != "flat-final-invocation" || calls != 1 {
		t.Fatalf("classification=%+v error=%v calls=%d", classified, err, calls)
	}
	if !reflect.DeepEqual(catalog, originalCatalog) || !reflect.DeepEqual(documents, originalDocuments) {
		t.Fatal("classification mutated caller-owned catalog or document")
	}
}

func TestClassifierProjectsPagedRootAndPageWithoutChangingRouting(t *testing.T) {
	catalog := Categories{Revision: 102, Categories: pagingTestCategories(257)}
	for index := range catalog.Categories {
		catalog.Categories[index].Description = fmt.Sprintf("Category %d %s", index, "data:image/webp;base64,UklGRg==")
	}
	document := ClassificationDocument{FileID: "file_paged", Path: "inbox/source.md", Content: "Beginning. data:image/png;base64,iVBORw0KGgo= Middle. Final source sentinel."}
	originalCatalog := Categories{Revision: catalog.Revision, Categories: append([]Category(nil), catalog.Categories...)}
	originalDocument := document
	calls := 0
	classifier := &Classifier{Provider: decisionsFunc(func(_ context.Context, request decisions.Request) (decisions.Response, error) {
		calls++
		if err := request.Validate(); err != nil {
			t.Errorf("hop %d request is invalid: %v", calls, err)
		}
		encoded, err := json.Marshal(request)
		if err != nil || strings.Contains(string(encoded), "data:image/") || strings.Contains(string(encoded), "UklGRg==") || strings.Contains(string(encoded), "iVBORw0KGgo=") {
			t.Errorf("hop %d leaked image data: %s error=%v", calls, encoded, err)
		}
		if calls == 1 {
			state := request.State.(map[string]any)
			pages := state["category_pages"].([]classifierCategoryPage)
			documents := state["documents"].([]ClassificationDocument)
			if len(pages) != 2 || pages[0].ID != "wiki_category_page_0001" || pages[1].ID != "wiki_category_page_0002" || len(pages[0].Categories) != decisions.MaxChoices || len(pages[1].Categories) != 2 || pages[1].Categories[0].ID != catalog.Categories[255].ID || pages[1].Categories[0].Description != "Category 255 [image omitted: visual content was not analyzed]" {
				t.Errorf("root page projection or cardinality changed: %+v", pages)
			}
			if len(documents) != 1 || documents[0].FileID != document.FileID || documents[0].Content != "Beginning. [image omitted: visual content was not analyzed] Middle. Final source sentinel." {
				t.Errorf("root document=%+v", documents)
			}
			if !strings.Contains(request.Questions[document.FileID].Instructions, "visual contents were not analyzed") {
				t.Error("root prompt omitted the visual-content disclosure")
			}
			return pagingChoiceResponse(request, "wiki_category_page_0002", "root-invocation"), nil
		}
		state := request.State.(map[string]any)
		categories := state["categories"].([]Category)
		documents := state["documents"].([]ClassificationDocument)
		criteria := request.Questions[document.FileID].Criteria.(map[string]string)
		if len(categories) != 2 || categories[0].ID != catalog.Categories[255].ID || categories[1].ID != catalog.Categories[256].ID || criteria[categories[0].ID] != categories[0].Name+": "+categories[0].Description || len(documents) != 1 || documents[0].Content != "Beginning. [image omitted: visual content was not analyzed] Middle. Final source sentinel." {
			t.Errorf("selected page projection changed: categories=%+v documents=%+v criteria=%+v", categories, documents, criteria)
		}
		if !strings.Contains(request.Questions[document.FileID].Instructions, "visual contents were not analyzed") {
			t.Error("page prompt omitted the visual-content disclosure")
		}
		return pagingChoiceResponse(request, catalog.Categories[255].ID, "page-final-invocation"), nil
	})}
	classified, err := classifier.Classify(context.Background(), actor("inbox"), catalog, []ClassificationDocument{document}, false)
	if err != nil || len(classified) != 1 || classified[0].CategoryID != catalog.Categories[255].ID || classified[0].CatalogRevision != catalog.Revision || classified[0].InvocationID != "page-final-invocation" || calls != 2 {
		t.Fatalf("classification=%+v error=%v calls=%d", classified, err, calls)
	}
	if !reflect.DeepEqual(catalog, originalCatalog) || document != originalDocument {
		t.Fatal("paged classification mutated caller-owned catalog or document")
	}
}

func TestClassifierQueryProjectsRequestAndChecksProjectedByteLimit(t *testing.T) {
	image := "data:image/png;base64,iVBORw0KGgo=" + strings.Repeat("A", 64<<10)
	category := Category{ID: "category_query", Name: "Name " + image, Description: "Description " + image, Revision: 19}
	index := Index{Revision: 37, IsComplete: true, Entries: []Entry{
		{ID: "entry_1", Type: "raw", TargetID: "source_1", Path: "wiki/raw/one.md", Description: "First " + image},
		{ID: "entry_2", Type: "artifact", TargetID: "artifact_2", Path: "wiki/artifacts/two.md", Description: "Second description"},
	}}
	question := "Find details " + image + " for the request."
	originalCategory := category
	originalIndex := Index{Revision: index.Revision, IsComplete: index.IsComplete, Entries: append([]Entry(nil), index.Entries...)}
	requestSize := 0
	calls := 0
	provider := decisionsFunc(func(_ context.Context, request decisions.Request) (decisions.Response, error) {
		calls++
		if err := request.Validate(); err != nil {
			t.Errorf("query request is invalid: %v", err)
		}
		encoded, err := json.Marshal(request)
		if err != nil || strings.Contains(string(encoded), "data:image/") || strings.Contains(string(encoded), "iVBORw0KGgo=") {
			t.Errorf("query request leaked image data: %s error=%v", encoded, err)
		}
		state := request.State.(map[string]any)
		modelCategory := state["category"].(Category)
		modelEntries := state["entries"].([]Entry)
		modelQuestion := state["request"].(string)
		if modelCategory.ID != category.ID || modelCategory.Revision != category.Revision || modelCategory.Name != "Name [image omitted: visual content was not analyzed]" || modelCategory.Description != "Description [image omitted: visual content was not analyzed]" {
			t.Errorf("query category=%+v", modelCategory)
		}
		if len(modelEntries) != 2 || modelEntries[0].ID != "entry_1" || modelEntries[1].ID != "entry_2" || modelEntries[0].Description != "First [image omitted: visual content was not analyzed]" || modelQuestion != "Find details [image omitted: visual content was not analyzed] for the request." {
			t.Errorf("query state=%+v question=%q", modelEntries, modelQuestion)
		}
		requestSize = len(encoded)
		answers := make(map[string]decisions.Answer, len(request.Questions))
		for entryID := range request.Questions {
			score := 0.9
			answers[entryID] = decisions.Answer{Type: "noul", Noul: &score}
		}
		return decisions.Response{Model: decisions.Model, Answers: answers}, nil
	})
	classifier := &Classifier{Provider: provider}
	result, err := classifier.Query(context.Background(), actor("retrieval"), index, category, question, 0.5)
	if err != nil || calls != 1 || requestSize >= len(question) || result.EvaluatedCount != 2 || len(result.Entries) != 2 {
		t.Fatalf("query=%+v error=%v calls=%d request_size=%d", result, err, calls, requestSize)
	}
	if !reflect.DeepEqual(category, originalCategory) || !reflect.DeepEqual(index, originalIndex) {
		t.Fatal("query mutated caller-owned category or index")
	}

	boundedCalls := 0
	bounded := &Classifier{MaxInputBytes: requestSize, Provider: decisionsFunc(func(_ context.Context, request decisions.Request) (decisions.Response, error) {
		boundedCalls++
		encoded, marshalErr := json.Marshal(request)
		if marshalErr != nil || len(encoded) != requestSize {
			t.Errorf("projected query bytes=%d error=%v want=%d", len(encoded), marshalErr, requestSize)
		}
		answers := make(map[string]decisions.Answer, len(request.Questions))
		for entryID := range request.Questions {
			score := 0.8
			answers[entryID] = decisions.Answer{Type: "noul", Noul: &score}
		}
		return decisions.Response{Model: decisions.Model, Answers: answers}, nil
	})}
	result, err = bounded.Query(context.Background(), actor("retrieval"), index, category, question, 0.5)
	if err != nil || !result.IsComplete || boundedCalls != 1 {
		t.Fatalf("bounded query=%+v error=%v calls=%d", result, err, boundedCalls)
	}

	result, err = bounded.Query(context.Background(), actor("retrieval"), index, category, strings.Repeat("x", requestSize), 0.5)
	if err != nil || result.IsComplete || len(result.Errors) != 1 || result.Errors[0] != "input_too_large" || boundedCalls != 1 {
		t.Fatalf("oversized transcribed query=%+v error=%v calls=%d", result, err, boundedCalls)
	}
}

func TestClassifierAppliesByteLimitAfterProjectionWithoutTruncatingText(t *testing.T) {
	image := "data:image/webp;base64," + strings.Repeat("A", 128<<10)
	document := ClassificationDocument{FileID: "file_bound", Path: "inbox/file.md", Content: "prefix sentinel " + image + " transcribed suffix sentinel"}
	catalog := Categories{Revision: 9, Categories: []Category{{ID: "category", Name: "Name", Description: "Description"}}}
	requestSize := 0
	first := &Classifier{Provider: decisionsFunc(func(_ context.Context, request decisions.Request) (decisions.Response, error) {
		encoded, err := json.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}
		requestSize = len(encoded)
		return pagingChoiceResponse(request, "category", "first"), nil
	})}
	if _, err := first.Classify(context.Background(), actor("inbox"), catalog, []ClassificationDocument{document}, false); err != nil {
		t.Fatal(err)
	}
	calls := 0
	bounded := &Classifier{MaxInputBytes: requestSize, Provider: decisionsFunc(func(_ context.Context, request decisions.Request) (decisions.Response, error) {
		calls++
		state := request.State.(map[string]any)
		modelDocument := state["documents"].([]ClassificationDocument)[0]
		if strings.Contains(modelDocument.Content, "data:image/") || !strings.HasPrefix(modelDocument.Content, "prefix sentinel ") || !strings.HasSuffix(modelDocument.Content, " transcribed suffix sentinel") {
			t.Errorf("projected source lost text or retained image data: %q", modelDocument.Content)
		}
		encoded, err := json.Marshal(request)
		if err != nil || len(encoded) != requestSize {
			t.Errorf("projected request size=%d error=%v want=%d", len(encoded), err, requestSize)
		}
		return pagingChoiceResponse(request, "category", "bounded-final"), nil
	})}
	classified, err := bounded.Classify(context.Background(), actor("inbox"), catalog, []ClassificationDocument{document}, false)
	if err != nil || calls != 1 || len(classified) != 1 || classified[0].InvocationID != "bounded-final" {
		t.Fatalf("bounded classification=%+v error=%v calls=%d", classified, err, calls)
	}

	oversized := document
	oversized.Content = strings.Repeat("transcribed text ", requestSize)
	if _, err = bounded.Classify(context.Background(), actor("inbox"), catalog, []ClassificationDocument{oversized}, false); ErrorCode(err) != "input_too_large" || calls != 1 {
		t.Fatalf("oversized transcription error=%v calls=%d", err, calls)
	}
}
