package orchestrator

import (
	"errors"
	"math"
	"strconv"
	"strings"
)

// Calculator expression evaluator ported from the pi exact_calculator
// extension: recursive descent over + - * / % ^, unary signs, parentheses,
// the pi/e constants and the abs..pow function family, with the same limits
// and error strings.

const (
	calcMaxLength         = 512
	calcMaxDepth          = 32
	calcMaxOperations     = 128
	calcMaxExponent       = 1000
	calcMaxRoundPrecision = 10

	calcSignificantDigits = 16
	calcScientificUpper   = 1e15
	calcScientificLower   = 1e-9
	calcIntegerFixedLimit = 1e17
)

// calcConstants maps the supported identifier constants.
var calcConstants = map[string]float64{
	"pi": math.Pi,
	"e":  math.E,
}

// calcFunction describes the accepted argument count of one function.
type calcFunction struct {
	min int
	max int
}

var calcFunctions = map[string]calcFunction{
	"abs":   {min: 1, max: 1},
	"sqrt":  {min: 1, max: 1},
	"cbrt":  {min: 1, max: 1},
	"exp":   {min: 1, max: 1},
	"ln":    {min: 1, max: 1},
	"log10": {min: 1, max: 1},
	"log":   {min: 1, max: 2},
	"sin":   {min: 1, max: 1},
	"cos":   {min: 1, max: 1},
	"tan":   {min: 1, max: 1},
	"asin":  {min: 1, max: 1},
	"acos":  {min: 1, max: 1},
	"atan":  {min: 1, max: 1},
	"floor": {min: 1, max: 1},
	"ceil":  {min: 1, max: 1},
	"round": {min: 1, max: 2},
	"min":   {min: 2, max: math.MaxInt},
	"max":   {min: 2, max: math.MaxInt},
	"pow":   {min: 2, max: 2},
}

// calculatorToolParams is the JSON schema of the calculator tool.
var calculatorToolParams = map[string]any{
	"type":     "object",
	"required": []string{"expression"},
	"properties": map[string]any{
		"expression": map[string]any{"type": "string", "description": "Mathematical expression to evaluate, e.g. \"2 + 3 * 4\" or \"sqrt(2)^2\""},
	},
}

// expressionEvaluator is the recursive descent parser state.
type expressionEvaluator struct {
	source     string
	position   int
	length     int
	depth      int
	operations int
}

func newExpressionEvaluator() *expressionEvaluator {
	return &expressionEvaluator{}
}

func (e *expressionEvaluator) evaluate(expression string) (float64, error) {
	if len(expression) > calcMaxLength {
		return 0, calcError("Expression is too long.")
	}
	if strings.TrimSpace(expression) == "" {
		return 0, calcError("Expression cannot be empty.")
	}
	e.source = expression
	e.position = 0
	e.length = len(expression)
	e.depth = 0
	e.operations = 0
	value, err := e.parseExpression()
	if err != nil {
		return 0, err
	}
	e.skipWhitespace()
	if e.position < e.length {
		return 0, calcError("Unexpected token in expression.")
	}
	return value, nil
}

func (e *expressionEvaluator) parseExpression() (float64, error) {
	value, err := e.parseTerm()
	if err != nil {
		return 0, err
	}
	for {
		e.skipWhitespace()
		switch e.peek() {
		case '+':
			e.position++
			if err := e.countOperation(); err != nil {
				return 0, err
			}
			right, err := e.parseTerm()
			if err != nil {
				return 0, err
			}
			value, err = e.checkFinite(value + right)
			if err != nil {
				return 0, err
			}
		case '-':
			e.position++
			if err := e.countOperation(); err != nil {
				return 0, err
			}
			right, err := e.parseTerm()
			if err != nil {
				return 0, err
			}
			value, err = e.checkFinite(value - right)
			if err != nil {
				return 0, err
			}
		default:
			return value, nil
		}
	}
}

func (e *expressionEvaluator) parseTerm() (float64, error) {
	value, err := e.parseUnary()
	if err != nil {
		return 0, err
	}
	for {
		e.skipWhitespace()
		switch e.peek() {
		case '*':
			e.position++
			if err := e.countOperation(); err != nil {
				return 0, err
			}
			right, err := e.parseUnary()
			if err != nil {
				return 0, err
			}
			value, err = e.checkFinite(value * right)
			if err != nil {
				return 0, err
			}
		case '/':
			e.position++
			if err := e.countOperation(); err != nil {
				return 0, err
			}
			right, err := e.parseUnary()
			if err != nil {
				return 0, err
			}
			value, err = e.divide(value, right)
			if err != nil {
				return 0, err
			}
		case '%':
			e.position++
			if err := e.countOperation(); err != nil {
				return 0, err
			}
			right, err := e.parseUnary()
			if err != nil {
				return 0, err
			}
			value, err = e.modulo(value, right)
			if err != nil {
				return 0, err
			}
		default:
			return value, nil
		}
	}
}

func (e *expressionEvaluator) parseUnary() (float64, error) {
	e.skipWhitespace()
	op := e.peek()
	if op == '+' || op == '-' {
		if err := e.beginNesting(); err != nil {
			return 0, err
		}
		e.position++
		if err := e.countOperation(); err != nil {
			return 0, err
		}
		operand, err := e.parseUnary()
		e.endNesting()
		if err != nil {
			return 0, err
		}
		if op == '-' {
			return -operand, nil
		}
		return operand, nil
	}
	return e.parsePower()
}

func (e *expressionEvaluator) parsePower() (float64, error) {
	base, err := e.parsePrimary()
	if err != nil {
		return 0, err
	}
	e.skipWhitespace()
	if e.peek() == '^' {
		if err := e.beginNesting(); err != nil {
			return 0, err
		}
		e.position++
		if err := e.countOperation(); err != nil {
			return 0, err
		}
		exponent, err := e.parseUnary()
		e.endNesting()
		if err != nil {
			return 0, err
		}
		return e.power(base, exponent)
	}
	return base, nil
}

func (e *expressionEvaluator) parsePrimary() (float64, error) {
	e.skipWhitespace()
	c := e.peek()
	if c == 0 {
		return 0, calcError("Unexpected end of expression.")
	}
	if isCalcDigit(c) || c == '.' {
		return e.parseNumber()
	}
	if isCalcLetter(c) {
		return e.parseIdentifier()
	}
	if c == '(' {
		if err := e.beginNesting(); err != nil {
			return 0, err
		}
		e.position++
		value, err := e.parseExpression()
		if err != nil {
			return 0, err
		}
		e.skipWhitespace()
		if e.peek() != ')' {
			return 0, calcError("Missing closing parenthesis.")
		}
		e.position++
		e.endNesting()
		return value, nil
	}
	return 0, calcError("Unexpected token in expression.")
}

func (e *expressionEvaluator) parseNumber() (float64, error) {
	start := e.position
	hasDigits := false
	hasDot := false
	for e.position < e.length {
		c := e.source[e.position]
		if isCalcDigit(c) {
			hasDigits = true
			e.position++
			continue
		}
		if c == '.' {
			if hasDot {
				return 0, calcError("Malformed number in expression.")
			}
			hasDot = true
			e.position++
			continue
		}
		if c == 'e' || c == 'E' {
			exponentDigits := e.position + 1
			if exponentDigits < e.length && (e.source[exponentDigits] == '+' || e.source[exponentDigits] == '-') {
				exponentDigits++
			}
			if exponentDigits >= e.length || !isCalcDigit(e.source[exponentDigits]) {
				break
			}
			e.position++
			if e.position < e.length && (e.source[e.position] == '+' || e.source[e.position] == '-') {
				e.position++
			}
			for e.position < e.length && isCalcDigit(e.source[e.position]) {
				e.position++
			}
			break
		}
		break
	}
	if !hasDigits {
		return 0, calcError("Malformed number in expression.")
	}
	literal := e.source[start:e.position]
	value, err := strconv.ParseFloat(literal, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return 0, calcError("Malformed number in expression.")
	}
	if !isFinite(value) {
		return 0, calcError("Number out of range in expression.")
	}
	return value, nil
}

func (e *expressionEvaluator) parseIdentifier() (float64, error) {
	start := e.position
	for e.position < e.length {
		c := e.source[e.position]
		if !isCalcLetter(c) && !isCalcDigit(c) {
			break
		}
		e.position++
	}
	name := strings.ToLower(e.source[start:e.position])
	e.skipWhitespace()
	if e.peek() == '(' {
		return e.parseFunctionCall(name)
	}
	if v, ok := calcConstants[name]; ok {
		return v, nil
	}
	return 0, calcError("Unknown identifier in expression.")
}

func (e *expressionEvaluator) parseFunctionCall(name string) (float64, error) {
	spec, ok := calcFunctions[name]
	if !ok {
		return 0, calcError("Unknown function in expression.")
	}
	if err := e.beginNesting(); err != nil {
		return 0, err
	}
	e.position++
	var args []float64
	e.skipWhitespace()
	if e.peek() != ')' {
		for {
			arg, err := e.parseExpression()
			if err != nil {
				return 0, err
			}
			args = append(args, arg)
			e.skipWhitespace()
			if e.peek() == ',' {
				e.position++
				e.skipWhitespace()
				continue
			}
			break
		}
	}
	if e.peek() != ')' {
		return 0, calcError("Missing closing parenthesis.")
	}
	e.position++
	e.endNesting()
	if len(args) < spec.min || len(args) > spec.max {
		return 0, calcError("Function argument count mismatch.")
	}
	if err := e.countOperation(); err != nil {
		return 0, err
	}
	return e.applyFunction(name, args)
}

func (e *expressionEvaluator) applyFunction(name string, args []float64) (float64, error) {
	for _, arg := range args {
		if !isFinite(arg) {
			return 0, calcError("Invalid function domain.")
		}
	}
	first := args[0]
	switch name {
	case "abs":
		return math.Abs(first), nil
	case "sqrt":
		return e.squareRoot(first)
	case "cbrt":
		return e.cubeRoot(first)
	case "exp":
		return e.checkFinite(math.Exp(first))
	case "ln":
		return e.logarithm(first, math.E)
	case "log10":
		return e.logarithm(first, 10)
	case "log":
		base := math.E
		if len(args) > 1 {
			base = args[1]
		}
		return e.logarithm(first, base)
	case "sin":
		return math.Sin(first), nil
	case "cos":
		return math.Cos(first), nil
	case "tan":
		return math.Tan(first), nil
	case "asin":
		return e.arcSine(first)
	case "acos":
		return e.arcCosine(first)
	case "atan":
		return math.Atan(first), nil
	case "floor":
		return math.Floor(first), nil
	case "ceil":
		return math.Ceil(first), nil
	case "round":
		precision := 0.0
		if len(args) > 1 {
			precision = args[1]
		}
		return e.round(first, precision)
	case "min":
		m := first
		for _, v := range args[1:] {
			m = math.Min(m, v)
		}
		return m, nil
	case "max":
		m := first
		for _, v := range args[1:] {
			m = math.Max(m, v)
		}
		return m, nil
	case "pow":
		return e.power(first, args[1])
	}
	return 0, calcError("Unknown function in expression.")
}

func (e *expressionEvaluator) squareRoot(value float64) (float64, error) {
	if value < 0 {
		return 0, calcError("Invalid function domain.")
	}
	return math.Sqrt(value), nil
}

func (e *expressionEvaluator) cubeRoot(value float64) (float64, error) {
	if value < 0 {
		return -math.Pow(-value, 1.0/3.0), nil
	}
	return math.Pow(value, 1.0/3.0), nil
}

func (e *expressionEvaluator) logarithm(value, base float64) (float64, error) {
	if value <= 0 || base <= 0 || base == 1 {
		return 0, calcError("Invalid function domain.")
	}
	return e.checkFinite(math.Log(value) / math.Log(base))
}

func (e *expressionEvaluator) arcSine(value float64) (float64, error) {
	if value < -1 || value > 1 {
		return 0, calcError("Invalid function domain.")
	}
	return math.Asin(value), nil
}

func (e *expressionEvaluator) arcCosine(value float64) (float64, error) {
	if value < -1 || value > 1 {
		return 0, calcError("Invalid function domain.")
	}
	return math.Acos(value), nil
}

func (e *expressionEvaluator) round(value, precision float64) (float64, error) {
	if precision != math.Floor(precision) {
		return 0, calcError("Round precision must be an integer.")
	}
	if math.Abs(precision) > calcMaxRoundPrecision {
		return 0, calcError("Round precision out of range.")
	}
	scale := math.Pow(10, precision)
	sign := 1.0
	if math.Signbit(value) {
		sign = -1.0
	}
	return sign * math.Round(math.Abs(value)*scale) / scale, nil
}

func (e *expressionEvaluator) power(base, exponent float64) (float64, error) {
	if math.Abs(exponent) > calcMaxExponent {
		return 0, calcError("Exponent out of range.")
	}
	if base == 0 && exponent < 0 {
		return 0, calcError("Division by zero.")
	}
	if base < 0 && exponent != math.Floor(exponent) {
		return 0, calcError("Invalid function domain.")
	}
	return e.checkFinite(math.Pow(base, exponent))
}

func (e *expressionEvaluator) divide(left, right float64) (float64, error) {
	if right == 0 {
		return 0, calcError("Division by zero.")
	}
	return e.checkFinite(left / right)
}

func (e *expressionEvaluator) modulo(left, right float64) (float64, error) {
	if right == 0 {
		return 0, calcError("Modulo by zero.")
	}
	return e.checkFinite(math.Mod(left, right))
}

func (e *expressionEvaluator) checkFinite(value float64) (float64, error) {
	if !isFinite(value) {
		return 0, calcError("Result is not a finite number.")
	}
	return value, nil
}

// isFinite reports whether value is neither NaN nor infinite.
func isFinite(value float64) bool {
	return !math.IsInf(value, 0) && !math.IsNaN(value)
}

func (e *expressionEvaluator) countOperation() error {
	e.operations++
	if e.operations > calcMaxOperations {
		return calcError("Too many operations in expression.")
	}
	return nil
}

func (e *expressionEvaluator) beginNesting() error {
	e.depth++
	if e.depth > calcMaxDepth {
		return calcError("Expression is too deeply nested.")
	}
	return nil
}

func (e *expressionEvaluator) endNesting() {
	e.depth--
}

func (e *expressionEvaluator) skipWhitespace() {
	for e.position < e.length && isCalcWhitespace(e.source[e.position]) {
		e.position++
	}
}

// peek returns the current byte, or 0 at the end of the source.
func (e *expressionEvaluator) peek() byte {
	if e.position >= e.length {
		return 0
	}
	return e.source[e.position]
}

func calcError(message string) error {
	return toolErr("calculator_error", message)
}

func isCalcDigit(c byte) bool {
	return c >= '0' && c <= '9'
}

func isCalcLetter(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isCalcWhitespace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

// evaluateExpression parses and evaluates expression.
func evaluateExpression(expression string) (float64, error) {
	return newExpressionEvaluator().evaluate(expression)
}

// executeCalculator implements the calculator tool: evaluates the expression
// argument and returns the formatted result.
func executeCalculator(args map[string]any) (string, error) {
	expression, ok := stringArg(args, "expression")
	if !ok {
		return "", toolErr("invalid_args", "expression is required")
	}
	result, err := evaluateExpression(expression)
	if err != nil {
		return "", err
	}
	return formatResult(result), nil
}

// formatResult renders value in the extension's style: plain integers below
// 1e17, fixed notation with up to 16 significant digits between 1e-9 and
// 1e15, scientific notation outside, and 0 for zero.
func formatResult(value float64) string {
	if value == 0 {
		return "0"
	}
	negative := value < 0
	absolute := math.Abs(value)
	if math.Floor(absolute) == absolute && absolute < calcIntegerFixedLimit {
		s := strconv.FormatFloat(absolute, 'f', -1, 64)
		if negative {
			return "-" + s
		}
		return s
	}
	mantissa, exponent := roundedMantissaAndExponent(absolute)
	var result string
	if absolute >= calcScientificUpper || absolute < calcScientificLower {
		result = toScientific(mantissa, exponent)
	} else {
		result = toFixed(mantissa, exponent)
	}
	if negative {
		return "-" + result
	}
	return result
}

// roundedMantissaAndExponent mirrors JS toExponential(16): the mantissa is
// rounded to 16 significant digits and the exponent adjusted when the
// rounding overflows.
func roundedMantissaAndExponent(value float64) (string, int) {
	scientific := strconv.FormatFloat(value, 'e', calcSignificantDigits, 64)
	index := strings.IndexByte(scientific, 'e')
	mantissa := scientific[:index]
	exponent, _ := strconv.Atoi(scientific[index+1:])
	digits := strings.ReplaceAll(mantissa, ".", "")
	prefix := digits[:calcSignificantDigits]
	if len(digits) > calcSignificantDigits && digits[calcSignificantDigits] >= '5' {
		n, _ := strconv.ParseInt(prefix, 10, 64)
		n++
		prefix = strconv.FormatInt(n, 10)
		if len(prefix) > calcSignificantDigits {
			prefix = "1" + strings.Repeat("0", calcSignificantDigits-1)
			exponent++
		}
	}
	return string(prefix[0]) + "." + prefix[1:], exponent
}

// toFixed renders mantissa × 10^exponent in fixed decimal notation.
func toFixed(mantissa string, exponent int) string {
	digits := strings.TrimRight(strings.ReplaceAll(mantissa, ".", ""), "0")
	pointPosition := exponent + 1
	if pointPosition >= len(digits) {
		return digits + strings.Repeat("0", pointPosition-len(digits))
	}
	if pointPosition <= 0 {
		return "0." + strings.Repeat("0", -pointPosition) + digits
	}
	return digits[:pointPosition] + "." + digits[pointPosition:]
}

// toScientific renders mantissa × 10^exponent in scientific notation without
// a plus sign on the exponent.
func toScientific(mantissa string, exponent int) string {
	m := strings.TrimRight(mantissa, "0")
	m = strings.TrimSuffix(m, ".")
	return m + "e" + strconv.Itoa(exponent)
}
