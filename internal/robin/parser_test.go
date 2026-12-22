package robin

import (
	"strings"
	"testing"
)

func TestParseSplitsPreambleMainAndSubflows(t *testing.T) {
	script := strings.Join([]string{
		"@@ConnectionString: ''",
		"@@Type: 'Local'",
		"IMPORT 'controlRepo.appmask' AS appmask",
		"@SENSITIVE: []",
		"@INPUT VarPedidos : { 'Type': 'Text', 'Default': $'''[",
		"  {",
		"    \"id\": 1",
		"  }",
		"]''' } ",
		"@OUTPUT Result : { 'Type': 'Text' }",
		"# Comentario con apóstrofo: don't break",
		"Variables.ConvertJsonToCustomObject Json: VarPedidos CustomObject=> Obj",
		"CALL 'Procesar Dynamics'",
		"FUNCTION 'Procesar Dynamics' GLOBAL",
		"    Display.ShowMessageDialog.ShowMessage Message: $'''Linea 1",
		"FUNCTION FakeInsideString GLOBAL",
		"END FUNCTION",
		"    IndentedInsideString'''",
		"    IF X = 1 THEN",
		"        SET Y TO 2",
		"    END",
		"END FUNCTION",
		"FUNCTION RET_Clientes ArgA, ArgB, OUTPUT OutOk, OUTPUT OutErr",
		"    SET OutOk TO True",
		"    SET OutErr TO ''",
		"END FUNCTION",
	}, "\r\n")

	parsed := Parse(script)

	if !strings.Contains(parsed.Preamble, "@INPUT VarPedidos") || !strings.Contains(parsed.Preamble, "@OUTPUT Result") {
		t.Fatalf("expected multiline @INPUT and @OUTPUT in preamble, got:\n%s", parsed.Preamble)
	}
	if strings.Contains(parsed.Main, "@INPUT") || strings.Contains(parsed.Main, "@@ConnectionString") {
		t.Fatalf("preamble leaked into Main:\n%s", parsed.Main)
	}
	if !strings.HasPrefix(parsed.Main, "# Comentario con apóstrofo") {
		t.Fatalf("unexpected Main start:\n%s", parsed.Main)
	}
	if !strings.Contains(parsed.Main, "CALL 'Procesar Dynamics'") {
		t.Fatalf("missing CALL in Main:\n%s", parsed.Main)
	}

	if len(parsed.Subflows) != 2 {
		t.Fatalf("expected 2 subflows, got %d: %+v", len(parsed.Subflows), parsed.Subflows)
	}

	sf0 := parsed.Subflows[0]
	if sf0.Name != "Procesar Dynamics" || !sf0.IsGlobal {
		t.Fatalf("unexpected subflow 0 header: %+v", sf0)
	}
	// Verify dedent stripped outer 4 spaces on code lines while preserving multiline string continuation indentation.
	if !strings.HasPrefix(sf0.Body, "Display.ShowMessageDialog.ShowMessage Message: $'''Linea 1\n") {
		t.Fatalf("subflow 0 was not properly dedented:\n%s", sf0.Body)
	}
	if !strings.Contains(sf0.Body, "\nFUNCTION FakeInsideString GLOBAL\nEND FUNCTION\n    IndentedInsideString'''\n") {
		t.Fatalf("multiline string inside subflow 0 was corrupted:\n%s", sf0.Body)
	}
	if !strings.Contains(sf0.Body, "\nIF X = 1 THEN\n    SET Y TO 2\nEND\n") {
		t.Fatalf("nested IF indentation inside subflow 0 was unexpected:\n%s", sf0.Body)
	}

	sf1 := parsed.Subflows[1]
	if sf1.Name != "RET_Clientes" || sf1.IsGlobal {
		t.Fatalf("unexpected subflow 1 header: %+v", sf1)
	}
	if len(sf1.InputParams) != 2 || sf1.InputParams[0] != "ArgA" || sf1.InputParams[1] != "ArgB" {
		t.Fatalf("unexpected input params: %+v", sf1.InputParams)
	}
	if len(sf1.OutputParams) != 2 || sf1.OutputParams[0] != "OutOk" || sf1.OutputParams[1] != "OutErr" {
		t.Fatalf("unexpected output params: %+v", sf1.OutputParams)
	}
	if sf1.Body != "SET OutOk TO True\nSET OutErr TO ''\n" {
		t.Fatalf("unexpected subflow 1 body:\n%q", sf1.Body)
	}
}

func TestParseExtractsPreambleArguments(t *testing.T) {
	script := strings.Join([]string{
		"@@Type: 'Local'",
		"@SENSITIVE: []",
		"@INPUT InConfigPath : { 'Description': 'Config file', 'FriendlyName': 'InConfigPath', 'Type': 'String', 'IsOptional': False, 'DefaultValue': 'C:\\\\cfg.json' }",
		"@INPUT InFlag : { 'Description': '', 'FriendlyName': 'Flag', 'Type': 'Boolean', 'IsOptional': True, 'DefaultValue': False }",
		"@OUTPUT OutCount : { 'Description': 'Total', 'FriendlyName': 'Total', 'Type': 'Number', 'IsOptional': False }",
		"SET X TO 1",
	}, "\n")

	parsed := Parse(script)
	if len(parsed.Arguments) != 3 {
		t.Fatalf("expected 3 parsed arguments, got %d: %+v", len(parsed.Arguments), parsed.Arguments)
	}
	if parsed.Arguments[0].Name != "InConfigPath" || parsed.Arguments[0].Direction != "Input" || parsed.Arguments[0].DataType != "Text" || parsed.Arguments[0].IsOptional {
		t.Fatalf("unexpected arg 0: %+v", parsed.Arguments[0])
	}
	if parsed.Arguments[1].Name != "InFlag" || parsed.Arguments[1].DataType != "Boolean" || !parsed.Arguments[1].IsOptional {
		t.Fatalf("unexpected arg 1: %+v", parsed.Arguments[1])
	}
	if parsed.Arguments[2].Name != "OutCount" || parsed.Arguments[2].Direction != "Output" || parsed.Arguments[2].DataType != "Number" {
		t.Fatalf("unexpected arg 2: %+v", parsed.Arguments[2])
	}
}
