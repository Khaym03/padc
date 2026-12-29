package robin_test

import (
	"strings"
	"testing"

	"github.com/Khaym03/padc/internal/kb"
	"github.com/Khaym03/padc/internal/robin"
)

func TestCheckUnitQuotedCallGotoLabel(t *testing.T) {
	idx, err := kb.LoadEmbedded()
	if err != nil {
		t.Fatalf("kb.LoadEmbedded() error = %v", err)
	}

	script := strings.Join([]string{
		"CALL 'Obtain File from Email'",
		"CALL 'Set Folder for Copy' Arg1: Val1 Out1=> Res",
		"CALL SimpleSubflow",
		"GOTO 'exit'",
		"GOTO exit_label",
		"LABEL 'exit'",
		"LABEL exit_label",
	}, "\n") + "\n"

	res := robin.CheckUnit(script, idx, robin.CheckOptions{
		Unit:      "Main",
		KnownVars: []string{"Val1"},
	})
	if res.ErrorCount != 0 {
		t.Fatalf("expected 0 errors for quoted CALL/GOTO/LABEL statements, got: %+v", res.Diagnostics)
	}
}
