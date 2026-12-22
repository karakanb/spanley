package spanley

import (
	"encoding/csv"
	"strings"
)

// WriteCSV writes a row whose text cells a spreadsheet can't mistake for formulas.
func WriteCSV(w *csv.Writer, fields []string) error {
	for i, v := range fields {
		trimmed := strings.TrimSpace(v)
		if trimmed != "" && strings.IndexByte("=+-@", trimmed[0]) >= 0 {
			fields[i] = "'" + v
		}
	}
	return w.Write(fields)
}
