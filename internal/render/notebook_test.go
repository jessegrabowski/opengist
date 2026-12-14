package render

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNotebookCells(t *testing.T) {
	cells, err := NotebookCells(`{"cells": [
		{"id": "intro", "cell_type": "markdown", "source": "# Title"},
		{"id": "fit-1", "cell_type": "code", "source": ["a = 1\n", "b = 2"]},
		{"cell_type": "code", "source": "no id"},
		{"id": 7, "cell_type": "code", "source": {"not": "text"}}
	]}`)
	require.NoError(t, err)
	require.Equal(t, []NotebookCell{
		{ID: "intro", Source: "# Title"},
		{ID: "fit-1", Source: "a = 1\nb = 2"},
		{ID: "", Source: "no id"},
		{ID: "", Source: ""},
	}, cells)

	_, err = NotebookCells(`{"cells": [`)
	require.Error(t, err)
}

func TestIsValidCellID(t *testing.T) {
	for id, valid := range map[string]bool{
		"a1b2c3d4":              true,
		"fit_model-2":           true,
		"":                      false,
		"has space":             false,
		`quote"`:                false,
		strings.Repeat("a", 64): true,
		strings.Repeat("a", 65): false,
	} {
		require.Equal(t, valid, IsValidCellID(id), id)
	}
}
