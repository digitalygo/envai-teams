package gateway

import (
	"encoding/base64"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPIIServiceFromEnvIsOptionalAndFailsClosed(t *testing.T) {
	for _, name := range []string{"PII_API_URL", "PII_API_TOKEN", "PII_DICTIONARY_KEK", "PII_DICTIONARY_KEY_ID", "PII_DICTIONARY_PREVIOUS_KEYS", "PII_DICTIONARY_RETENTION_DAYS", "PII_ANALYSIS_TIMEOUT"} {
		t.Setenv(name, "")
	}
	service, err := piiServiceFromEnv(nil)
	if err != nil || service != nil {
		t.Fatalf("empty PII config service=%v error=%v", service, err)
	}

	t.Setenv("PII_API_URL", "http://pii.internal")
	if service, err = piiServiceFromEnv(&pgxpool.Pool{}); err == nil || service != nil {
		t.Fatalf("partial PII config service=%v error=%v", service, err)
	}
}

func TestPIIServiceFromEnvBuildsBoundedDependencies(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func()
	}{
		{name: "defaults"},
		{name: "configured retention and timeout", mutate: func() {
			t.Setenv("PII_DICTIONARY_RETENTION_DAYS", "30")
			t.Setenv("PII_ANALYSIS_TIMEOUT", "45s")
			t.Setenv("PII_DICTIONARY_KEY_ID", "active")
			t.Setenv("PII_DICTIONARY_PREVIOUS_KEYS", `{"previous":"`+base64.StdEncoding.EncodeToString(make([]byte, 32))+`"}`)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, name := range []string{"PII_API_URL", "PII_API_TOKEN", "PII_DICTIONARY_KEK", "PII_DICTIONARY_KEY_ID", "PII_DICTIONARY_PREVIOUS_KEYS", "PII_DICTIONARY_RETENTION_DAYS", "PII_ANALYSIS_TIMEOUT"} {
				t.Setenv(name, "")
			}
			t.Setenv("PII_API_URL", "http://pii.internal")
			t.Setenv("PII_API_TOKEN", "fixture-secret")
			t.Setenv("PII_DICTIONARY_KEK", base64.StdEncoding.EncodeToString(make([]byte, 32)))
			if test.mutate != nil {
				test.mutate()
			}
			service, err := piiServiceFromEnv(&pgxpool.Pool{})
			if err != nil || service == nil {
				t.Fatalf("service=%v error=%v", service, err)
			}
		})
	}
}

func TestPIIServiceFromEnvRejectsInvalidValues(t *testing.T) {
	for _, test := range []struct {
		name  string
		field string
		value string
	}{
		{name: "invalid key", field: "PII_DICTIONARY_KEK", value: "not-base64"},
		{name: "invalid timeout", field: "PII_ANALYSIS_TIMEOUT", value: "0s"},
		{name: "unbounded timeout", field: "PII_ANALYSIS_TIMEOUT", value: "6m"},
		{name: "invalid retention", field: "PII_DICTIONARY_RETENTION_DAYS", value: "0"},
		{name: "invalid previous keys", field: "PII_DICTIONARY_PREVIOUS_KEYS", value: "[]"},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, name := range []string{"PII_API_URL", "PII_API_TOKEN", "PII_DICTIONARY_KEK", "PII_DICTIONARY_KEY_ID", "PII_DICTIONARY_PREVIOUS_KEYS", "PII_DICTIONARY_RETENTION_DAYS", "PII_ANALYSIS_TIMEOUT"} {
				t.Setenv(name, "")
			}
			t.Setenv("PII_API_URL", "http://pii.internal")
			t.Setenv("PII_API_TOKEN", "fixture-secret")
			t.Setenv("PII_DICTIONARY_KEK", base64.StdEncoding.EncodeToString(make([]byte, 32)))
			t.Setenv(test.field, test.value)
			if service, err := piiServiceFromEnv(&pgxpool.Pool{}); err == nil || service != nil {
				t.Fatalf("service=%v error=%v", service, err)
			}
		})
	}
}
