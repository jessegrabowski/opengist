package render

import (
	"encoding/json"
	"regexp"
	"strings"
)

// NotebookCell is a cell of a Jupyter notebook: its nbformat id, empty for a
// notebook older than nbformat 4.5, and its source.
type NotebookCell struct {
	ID     string
	Source string
}

// cellID is the nbformat pattern of a cell id.
var cellID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

// IsValidCellID reports whether id is a cell id as nbformat defines it.
func IsValidCellID(id string) bool {
	return cellID.MatchString(id)
}

// NotebookCells returns the cells of the notebook JSON content, or an error
// when content is not JSON. A cell id or source of an unexpected type reads as
// empty.
func NotebookCells(content string) ([]NotebookCell, error) {
	var notebook struct {
		Cells []struct {
			ID     json.RawMessage `json:"id"`
			Source json.RawMessage `json:"source"`
		} `json:"cells"`
	}
	if err := json.Unmarshal([]byte(content), &notebook); err != nil {
		return nil, err
	}

	cells := make([]NotebookCell, 0, len(notebook.Cells))
	for _, cell := range notebook.Cells {
		var id string
		_ = json.Unmarshal(cell.ID, &id)
		cells = append(cells, NotebookCell{ID: id, Source: joinSource(cell.Source)})
	}
	return cells, nil
}

// joinSource reads a cell source, which nbformat allows as a string or as a
// list of strings.
func joinSource(source json.RawMessage) string {
	var text string
	if json.Unmarshal(source, &text) == nil {
		return text
	}
	var lines []string
	if json.Unmarshal(source, &lines) == nil {
		return strings.Join(lines, "")
	}
	return ""
}
