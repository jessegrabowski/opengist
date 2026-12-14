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
		{"id": 7, "cell_type": "code", "source": {"not": "text"}},
		{"id": "cased", "cell_type": "code", "source": "shown", "Source": "hidden"}
	]}`)
	require.NoError(t, err)
	require.Equal(t, []NotebookCell{
		{ID: "intro", Type: "markdown", Source: "# Title"},
		{ID: "fit-1", Type: "code", Source: "a = 1\nb = 2"},
		{ID: "", Type: "code", Source: "no id"},
		{ID: "", Type: "code", Source: ""},
		{ID: "cased", Type: "code", Source: "shown"},
	}, cells)

	_, err = NotebookCells(`{"cells": [`)
	require.Error(t, err)
}

func TestNotebookCellLines(t *testing.T) {
	for source, lines := range map[string][]string{
		"":                 {},
		"a = 1":            {"a = 1"},
		"a = 1\n":          {"a = 1"},
		"a = 1\r\nb = 2\r": {"a = 1", "b = 2"},
		"a = 1\n\n":        {"a = 1", ""},
	} {
		require.Equal(t, lines, NotebookCell{Source: source}.Lines(), source)
	}

	hash := NotebookCell{Source: "a = 1\nb = 2"}.SourceHash()
	require.Equal(t, hash, NotebookCell{Source: "a = 1\r\nb = 2\n"}.SourceHash())
	require.NotEqual(t, hash, NotebookCell{Source: "a = 1\nb = 3"}.SourceHash())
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
