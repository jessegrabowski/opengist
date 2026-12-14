package render

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"
)

// NotebookCell is a cell of a Jupyter notebook: its nbformat id, empty for a
// notebook older than nbformat 4.5, its type, such as "code" or "markdown",
// and its source.
type NotebookCell struct {
	ID     string
	Type   string
	Source string
}

// cellLineBreaks turns every line break into "\n", as the gist page does when
// it numbers the lines of a code cell.
var cellLineBreaks = strings.NewReplacer("\r\n", "\n", "\r", "\n")

// Lines returns the lines of the cell's source, numbered as the gist page
// numbers them: a line break that ends the source starts no further line.
func (cell NotebookCell) Lines() []string {
	lines := strings.Split(cellLineBreaks.Replace(cell.Source), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// SourceHash returns a hash of the cell's lines, which changes whenever they
// do.
func (cell NotebookCell) SourceHash() string {
	sum := sha256.Sum256([]byte(strings.Join(cell.Lines(), "\n")))
	return hex.EncodeToString(sum[:])
}

// cellID is the nbformat pattern of a cell id.
var cellID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

// IsValidCellID reports whether id is a cell id as nbformat defines it.
func IsValidCellID(id string) bool {
	return cellID.MatchString(id)
}

// NotebookCells returns the cells of the notebook JSON content, or an error
// when content is not JSON. Keys are matched exactly, as the browser reads
// them, so a key that differs only in case is ignored. A cell id, type or
// source of an unexpected type reads as empty.
func NotebookCells(content string) ([]NotebookCell, error) {
	var notebook map[string]json.RawMessage
	if err := json.Unmarshal([]byte(content), &notebook); err != nil {
		return nil, err
	}
	var rawCells []map[string]json.RawMessage
	_ = json.Unmarshal(notebook["cells"], &rawCells)

	cells := make([]NotebookCell, 0, len(rawCells))
	for _, cell := range rawCells {
		var id, cellType string
		_ = json.Unmarshal(cell["id"], &id)
		_ = json.Unmarshal(cell["cell_type"], &cellType)
		cells = append(cells, NotebookCell{ID: id, Type: cellType, Source: joinSource(cell["source"])})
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
