package orchestrator

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v4"
)

func modelSelectionRows() *pgxmock.Rows {
	return pgxmock.NewRows([]string{"upstream_available", "sunset_passed", "context_length", "architecture", "supported_parameters"})
}

func TestStoreValidateModelSelection(t *testing.T) {
	architecture := []byte(`{"input_modalities":["text","image"],"output_modalities":["text"]}`)
	supported := []byte(`["temperature","tools"]`)
	for _, tc := range []struct {
		name     string
		row      *pgxmock.Rows
		hasRow   bool
		want     error
		queryErr error
	}{
		{name: "known compatible without prices", row: modelSelectionRows().AddRow(true, false, 128000, architecture, supported), hasRow: true},
		{name: "absent catalog id", row: modelSelectionRows(), want: ErrUnknownModel},
		{name: "catalog query failure", row: modelSelectionRows(), want: ErrModelCatalogUnavailable, queryErr: errors.New("catalog offline")},
		{name: "upstream unavailable", row: modelSelectionRows().AddRow(false, false, 128000, architecture, supported), hasRow: true, want: ErrModelUnavailable},
		{name: "sunset passed", row: modelSelectionRows().AddRow(true, true, 128000, architecture, supported), hasRow: true, want: ErrModelUnavailable},
		{name: "missing context", row: modelSelectionRows().AddRow(true, false, nil, architecture, supported), hasRow: true, want: ErrModelIncompatible},
		{name: "missing architecture", row: modelSelectionRows().AddRow(true, false, 128000, nil, supported), hasRow: true, want: ErrModelIncompatible},
		{name: "missing text output", row: modelSelectionRows().AddRow(true, false, 128000, []byte(`{"input_modalities":["text"],"output_modalities":["image"]}`), supported), hasRow: true, want: ErrModelIncompatible},
		{name: "missing text input", row: modelSelectionRows().AddRow(true, false, 128000, []byte(`{"input_modalities":["image"],"output_modalities":["text"]}`), supported), hasRow: true, want: ErrModelIncompatible},
		{name: "missing tools", row: modelSelectionRows().AddRow(true, false, 128000, architecture, []byte(`["temperature"]`)), hasRow: true, want: ErrModelIncompatible},
		{name: "invalid capabilities", row: modelSelectionRows().AddRow(true, false, 128000, []byte(`not-json`), supported), hasRow: true, want: ErrModelIncompatible},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := newStoreMock(t)
			query := expectQuery(mock, modelSelectionQuery).WithArgs("vendor/exact")
			if tc.queryErr != nil {
				query.WillReturnError(tc.queryErr)
			} else if tc.hasRow {
				query.WillReturnRows(tc.row)
			} else {
				query.WillReturnError(pgx.ErrNoRows)
			}
			err := NewStore(mock).ValidateModelSelection(context.Background(), "vendor/exact")
			if !errors.Is(err, tc.want) && (err != nil || tc.want != nil) {
				t.Fatalf("ValidateModelSelection() error = %v, want %v", err, tc.want)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
