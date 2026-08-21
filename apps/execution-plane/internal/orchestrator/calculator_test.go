package orchestrator

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// The expected values below are golden outputs of the reference
// exact_calculator extension (the TypeScript evaluator), generated with
// Node: expressions in, formatResult strings out.

func TestCalculatorEvaluate(t *testing.T) {
	t.Parallel()
	cases := []struct {
		expr string
		want string
	}{
		// Operator precedence and parentheses.
		{"2 + 3 * 4", "14"},
		{"(2 + 3) * 4", "20"},
		{"1 + 2 * 3 - 4 / 2", "5"},
		{"2*(3+4)", "14"},
		{"100 / 8", "12.5"},
		// Exponents: right-associative, unary in the exponent.
		{"2^10", "1024"},
		{"2^-2", "0.25"},
		{"2^3^2", "512"},
		{"10 ^ 5", "100000"},
		{"-3^2", "-9"},
		{"(-3)^2", "9"},
		// Unary signs and modulo.
		{"-5 + 3", "-2"},
		{"+5", "5"},
		{"7 - -3", "10"},
		{"7+-3", "4"},
		{"10 % 3", "1"},
		{"3 % 2", "1"},
		{"2 % 0.5", "0"},
		// Constants (case-insensitive) and numbers.
		{"pi", "3.141592653589793"},
		{"e", "2.718281828459045"},
		{"PI", "3.141592653589793"},
		{"E", "2.718281828459045"},
		{"1e3", "1000"},
		{"1.5e2", "150"},
		{"-2.5e2", "-250"},
		{".5", "0.5"},
		{"5.", "5"},
		{"1e-999", "0"},
		// Functions.
		{"abs(-5)", "5"},
		{"sqrt(2)^2", "2"},
		{"sqrt(0)", "0"},
		{"cbrt(27)", "3"},
		{"cbrt(-8)", "-2"},
		{"cbrt(1000)", "9.999999999999998"},
		{"exp(0)", "1"},
		{"ln(e)", "1"},
		{"log10(1000)", "3"},
		{"log(2.718281828459045)", "1"},
		{"log(100, 10)", "2"},
		{"log(8, 2)", "3"},
		{"sin(0)", "0"},
		{"sin(pi/2)", "1"},
		{"cos(0)", "1"},
		{"cos(pi)", "-1"},
		{"tan(0)", "0"},
		{"tan(pi/4)", "0.9999999999999998"}, // reference V8 yields ...9999: 1-ULP libm difference
		{"asin(1)", "1.570796326794897"},
		{"acos(1)", "0"},
		{"atan(1)", "0.7853981633974483"},
		{"SiN(0)", "0"},
		{"floor(2.7)", "2"},
		{"floor(-2.5)", "-3"},
		{"ceil(2.1)", "3"},
		{"ceil(-2.5)", "-2"},
		{"round(2.567, 2)", "2.57"},
		{"round(2.675, 2)", "2.68"},
		{"round(2.5)", "3"},
		{"round(-2.5)", "-3"},
		{"round(123.456, -2)", "100"},
		{"min(3, 1, 2)", "1"},
		{"min(-1, -2)", "-2"},
		{"max(3, 1, 2)", "3"},
		{"max(-1, -2)", "-1"},
		{"pow(2, 8)", "256"},
		{"abs(-0)", "0"},
		{"abs(-0.5)", "0.5"},
		// Formatting: fixed vs scientific, integers, negatives.
		{"2/3", "0.6666666666666666"},
		{"0.1 + 0.2", "0.3"},
		{"1/3", "0.3333333333333333"},
		{"1e15", "1000000000000000"},
		{"1e16", "10000000000000000"},
		{"1e17", "1e17"},
		{"9999999999999999", "10000000000000000"},
		{"2^53", "9007199254740992"},
		{"2^53 - 1", "9007199254740991"},
		{"12345678901234567890", "1.234567890123457e19"},
		{"100000000000000000000", "1e20"},
		{"123456789.123456789", "123456789.1234568"},
		{"-123.456", "-123.456"},
		{"0.0000000001", "1e-10"},
		{"0.000000001", "0.000000001"},
		{"1e-9", "0.000000001"},
		{"1e-10", "1e-10"},
		{"0.0000000000000000001", "1e-19"},
		{"2^1000", "1.071508607186267e301"},
		{"0.5^1000", "9.332636185032189e-302"},
		{"1e308", "1e308"},
		{"1.7976931348623157e308", "1.797693134862316e308"},
		{"-0", "0"},
	}
	for _, tt := range cases {
		tt := tt
		t.Run(tt.expr, func(t *testing.T) {
			t.Parallel()
			got, err := executeCalculator(map[string]any{"expression": tt.expr})
			if err != nil {
				t.Fatalf("calculator(%q) error = %v", tt.expr, err)
			}
			if got != tt.want {
				t.Errorf("calculator(%q) = %q, want %q", tt.expr, got, tt.want)
			}
		})
	}
}

func TestCalculatorErrors(t *testing.T) {
	t.Parallel()
	cases := []struct {
		expr string
		want string
	}{
		{"pow(0, -1)", "Division by zero."},
		{"1/0", "Division by zero."},
		{"5 % 0", "Modulo by zero."},
		{"sqrt(-1)", "Invalid function domain."},
		{"log(0)", "Invalid function domain."},
		{"log(-1)", "Invalid function domain."},
		{"asin(2)", "Invalid function domain."},
		{"acos(-2)", "Invalid function domain."},
		{"2^1001", "Exponent out of range."},
		{"0.5^1074", "Exponent out of range."},
		{"exp(1000)", "Result is not a finite number."},
		{"min()", "Function argument count mismatch."},
		{"max()", "Function argument count mismatch."},
		{"pow(1)", "Function argument count mismatch."},
		{"min(5)", "Function argument count mismatch."},
		{"round(1.2345, 11)", "Round precision out of range."},
		{"round(1.5, 1.5)", "Round precision must be an integer."},
		{"unknown_thing", "Unknown identifier in expression."},
		{"unknown_fn(1)", "Unknown identifier in expression."},
		{"2 +", "Unexpected end of expression."},
		{"()", "Unexpected token in expression."},
		{"(1", "Missing closing parenthesis."},
		{"1..2", "Malformed number in expression."},
		{"1e999", "Number out of range in expression."},
		{"1.8e308", "Number out of range in expression."},
		{"10 %% 3", "Unexpected token in expression."},
		{"", "Expression cannot be empty."},
		{"   ", "Expression cannot be empty."},
		{strings.Repeat("1+", 300) + "1", "Expression is too long."},
		{strings.Repeat("(", 40) + "1" + strings.Repeat(")", 40), "Expression is too deeply nested."},
		{strings.Repeat("1+", 130) + "1", "Too many operations in expression."},
	}
	for _, tt := range cases {
		tt := tt
		t.Run(tt.expr, func(t *testing.T) {
			t.Parallel()
			got, err := executeCalculator(map[string]any{"expression": tt.expr})
			if err == nil {
				t.Fatalf("calculator(%q) = %q, want error %q", tt.expr, got, tt.want)
			}
			if err.Error() != tt.want {
				t.Errorf("calculator(%q) error = %q, want %q", tt.expr, err.Error(), tt.want)
			}
			var te *toolError
			if !errors.As(err, &te) || te.code != "calculator_error" {
				t.Errorf("calculator(%q) error code = %v, want calculator_error", tt.expr, err)
			}
		})
	}
}

func TestCalculatorToolThroughSwitch(t *testing.T) {
	t.Parallel()
	rt := &Runtime{}
	content, kind, isError, usage := rt.executeSubagentTool(context.Background(), nil, nil, ToolCall{
		Name: "calculator", Arguments: `{"expression":"2 + 3 * 4"}`,
	})
	if isError {
		t.Fatalf("calculator errored: %s", content)
	}
	if content != "14" {
		t.Errorf("calculator content = %q, want 14", content)
	}
	if kind != ToolKindServer {
		t.Errorf("calculator kind = %q, want server", kind)
	}
	if usage != nil {
		t.Errorf("calculator usage = %v, want nil", usage)
	}

	// Missing expression maps to invalid_args.
	content, kind, isError, usage = rt.executeSubagentTool(context.Background(), nil, nil, ToolCall{
		Name: "calculator", Arguments: `{}`,
	})
	if !isError || !strings.Contains(content, `"invalid_args"`) || !strings.Contains(content, "expression is required") {
		t.Errorf("calculator missing expression error = %q, want invalid_args/expression is required", content)
	}
	if kind != ToolKindServer {
		t.Errorf("calculator error kind = %q, want server", kind)
	}
	if usage != nil {
		t.Errorf("calculator error usage = %v, want nil", usage)
	}
}
