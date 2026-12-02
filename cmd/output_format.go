package cmd

import (
	"strings"

	"github.com/agnieszka-app/aga/internal/i18n"
)

const (
	formatTable = "table"
	formatJSON  = "json"
	formatCSV   = "csv"
)

// parseOutputFormat validates a --format value, case-insensitively
func parseOutputFormat(s string) (string, error) {
	switch format := strings.ToLower(strings.TrimSpace(s)); format {
	case formatTable, formatJSON, formatCSV:
		return format, nil
	default:
		return "", i18n.Errorf("unknown format %q, expected table, json or csv", s)
	}
}

// nonNil returns an empty slice for nil, so JSON output is [] rather than null
func nonNil[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}
