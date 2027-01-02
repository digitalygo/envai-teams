package pii

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestAnalysisWireUsesSelectedCategories(t *testing.T) {
	want := []string{"BUILDINGNUM", "CATASTO", "CF", "CREDITCARDNUMBER", "EMAIL", "FULLNAME", "IBAN", "ID_DOC", "ORG", "PIVA", "STREET", "TARGA", "TELEPHONENUM"}
	seed := map[string]string{"[DATE_4]": "2025-03-20", "[AMOUNT_2]": "90 EUR", "[AGE_2]": "32", "[ZIPCODE_3]": "43121"}
	original := "Historical [DATE_4] [ZIPCODE_3]; quanto fa 10532€ + 1023€ ?; email fixture@example.test"
	masked := "Historical [DATE_4] [ZIPCODE_3]; quanto fa 10532€ + 1023€ ?; email [EMAIL_1]"
	response := analysisResponse{Results: []analysisResult{{InputID: "text", AnonymizedText: masked, Statistics: &analysisStatistics{PlaceholderCount: 3}}}, DictionaryDelta: map[string]string{"[EMAIL_1]": "fixture@example.test"}}
	for _, mode := range []string{"text", "files", "files+text"} {
		t.Run(mode, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var categories []string
				var dictionary map[string]string
				var got analysisResponse
				if mode == "text" {
					var input struct {
						Text       string            `json:"text"`
						Dictionary map[string]string `json:"dictionary"`
						Categories []string          `json:"categories"`
					}
					if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
						t.Errorf("decode: %v", err)
						w.WriteHeader(400)
						return
					}
					if input.Text != original {
						t.Error("original text changed")
					}
					categories, dictionary = input.Categories, input.Dictionary
					got = response
				} else {
					_, fields, _ := parseFileMultipart(t, r)
					if len(r.MultipartForm.Value["categories"]) != 1 {
						t.Error("expected one categories field")
					}
					if err := json.Unmarshal([]byte(fields["categories"]), &categories); err != nil {
						t.Errorf("categories: %v", err)
					}
					if err := json.Unmarshal([]byte(fields["dictionary"]), &dictionary); err != nil {
						t.Errorf("dictionary: %v", err)
					}
					got = analysisResponse{Results: []analysisResult{{InputID: "file_1", AnonymizedText: masked, Statistics: &analysisStatistics{PlaceholderCount: 3}}}, DictionaryDelta: response.DictionaryDelta}
					if mode == "files+text" {
						if fields["text"] != original {
							t.Error("original text changed")
						}
						got.Results = append(got.Results, response.Results...)
					} else if _, ok := fields["text"]; ok {
						t.Error("unexpected text")
					}
				}
				if !slices.Equal(categories, want) {
					t.Errorf("categories got %v want %v", categories, want)
				}
				if !maps.Equal(dictionary, seed) {
					t.Error("legacy seed changed")
				}
				if err := json.NewEncoder(w).Encode(got); err != nil {
					t.Errorf("encode: %v", err)
				}
			}))
			defer server.Close()
			if mode == "text" {
				c, err := NewClient(ClientConfig{BaseURL: server.URL, Token: "fixture-token"})
				if err != nil {
					t.Fatal(err)
				}
				out, delta, err := c.Analyze(context.Background(), original, seed)
				if err != nil || out != masked || !maps.Equal(delta, response.DictionaryDelta) {
					t.Fatalf("unexpected result: %v %v %v", out, delta, err)
				}
			} else {
				txt := ""
				if mode == "files+text" {
					txt = original
				}
				c := fileTestClient(t, server)
				out, err := c.AnalyzeFiles(context.Background(), []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-fixture")}}, txt, seed)
				if err != nil || len(out.Files) != 1 || out.Files[0] != masked || !maps.Equal(out.Delta, response.DictionaryDelta) {
					t.Fatalf("unexpected result: %+v %v", out, err)
				}
			}
			if err := ValidateKnownPlaceholders("[DATE_4] [AMOUNT_2] [AGE_2] [ZIPCODE_3]", seed); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAnalysisWireRejectsNewDisabledCategories(t *testing.T) {
	for _, category := range []string{"DOCID", "CITY", "PROVINCE", "DATE", "TIME", "AMOUNT", "URL", "IPADDR", "AGE", "GENDER", "ZIPCODE"} {
		for _, mode := range []string{"text", "files"} {
			t.Run(category+"/"+mode, func(t *testing.T) {
				token := fmt.Sprintf("[%s_1]", category)
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					id := "text"
					if mode == "files" {
						id = "file_1"
					}
					if err := json.NewEncoder(w).Encode(analysisResponse{Results: []analysisResult{{InputID: id, AnonymizedText: "New " + token, Statistics: &analysisStatistics{PlaceholderCount: 1}}}, DictionaryDelta: map[string]string{token: "fixture"}}); err != nil {
						t.Errorf("encode: %v", err)
					}
				}))
				defer server.Close()
				if mode == "text" {
					c, err := NewClient(ClientConfig{BaseURL: server.URL, Token: "fixture-token"})
					if err != nil {
						t.Fatal(err)
					}
					out, delta, err := c.Analyze(context.Background(), "New fixture", nil)
					if !errors.Is(err, ErrInvalidResponse) || out != "" || delta != nil {
						t.Fatalf("disabled new delta accepted: %s %v %v", out, delta, err)
					}
				} else {
					c := fileTestClient(t, server)
					out, err := c.AnalyzeFiles(context.Background(), []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-fixture")}}, "", nil)
					if !errors.Is(err, ErrInvalidResponse) || len(out.Files) != 0 || out.Delta != nil {
						t.Fatalf("disabled new delta accepted: %+v %v", out, err)
					}
				}
			})
		}
	}
}

// A disabled category is no longer allocated, but an existing signed seed
// reference can be returned without a new dictionary entry.
func TestSelectedCategoriesPreserveExistingSeedIdentity(t *testing.T) {
	seed := map[string]string{"[DATE_4]": "2025-03-20", "[AMOUNT_2]": "90 EUR", "[ZIPCODE_3]": "43121"}
	original := "Historical 2025-03-20 and 90 EUR and 43121"
	masked := "Historical [DATE_4] and [AMOUNT_2] and [ZIPCODE_3]"
	for _, mode := range []string{"text", "files"} {
		t.Run(mode, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				id := "text"
				if mode == "files" {
					id = "file_1"
				}
				if err := json.NewEncoder(w).Encode(analysisResponse{
					Results:         []analysisResult{{InputID: id, AnonymizedText: masked, Statistics: &analysisStatistics{PlaceholderCount: 3}}},
					DictionaryDelta: map[string]string{},
				}); err != nil {
					t.Errorf("encode: %v", err)
				}
			}))
			defer server.Close()
			if mode == "text" {
				c, err := NewClient(ClientConfig{BaseURL: server.URL, Token: "fixture-token"})
				if err != nil {
					t.Fatal(err)
				}
				out, delta, err := c.Analyze(context.Background(), original, seed)
				if err != nil || out != masked || len(delta) != 0 {
					t.Fatalf("existing seed rejected: %q %v %v", out, delta, err)
				}
			} else {
				c := fileTestClient(t, server)
				out, err := c.AnalyzeFiles(context.Background(), []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-fixture")}}, "", seed)
				if err != nil || len(out.Files) != 1 || out.Files[0] != masked || len(out.Delta) != 0 {
					t.Fatalf("existing seed rejected: %+v %v", out, err)
				}
			}
			if !maps.Equal(seed, map[string]string{"[DATE_4]": "2025-03-20", "[AMOUNT_2]": "90 EUR", "[ZIPCODE_3]": "43121"}) {
				t.Fatal("seed mutated")
			}
		})
	}
}
