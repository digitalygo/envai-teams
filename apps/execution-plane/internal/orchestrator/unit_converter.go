package orchestrator

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Unit converter ported from the pi exact_unit-converter extension: the full
// category table, alias lookup, canonical-base conversion with affine
// offsets for temperature, and the extension number formatting.

// unitDefinition describes one unit of measure: display name, the factor to
// the category canonical base and an affine offset (temperature only).
type unitDefinition struct {
	display string
	factor  float64
	offset  float64
	aliases []string
}

// unitEntry is one unit of a category, keyed by its canonical name.
type unitEntry struct {
	key string
	def unitDefinition
}

// unitCategory groups units of the same physical quantity under one
// canonical base. affine marks temperature-like scales with an offset.
type unitCategory struct {
	name   string
	base   string
	affine bool
	units  []unitEntry
}

// resolvedUnit is a unit found through the lookup, with its category.
type resolvedUnit struct {
	category *unitCategory
	unit     *unitDefinition
}

// unitCategories is the full category table, in the extension's order.
var unitCategories = []unitCategory{
	{
		name: "data size", base: "B", affine: false,
		units: []unitEntry{
			{"B", unitDefinition{"B", 1, 0, []string{"byte", "bytes"}}},
			{"kB", unitDefinition{"kB", 1000, 0, []string{"kilobyte"}}},
			{"MB", unitDefinition{"MB", 1000000, 0, []string{"megabyte"}}},
			{"GB", unitDefinition{"GB", 1000000000, 0, []string{"gigabyte"}}},
			{"TB", unitDefinition{"TB", 1000000000000, 0, []string{"terabyte"}}},
			{"PB", unitDefinition{"PB", 1000000000000000, 0, []string{"petabyte"}}},
			{"KiB", unitDefinition{"KiB", 1024, 0, []string{"kibibyte"}}},
			{"MiB", unitDefinition{"MiB", 1048576, 0, []string{"mebibyte"}}},
			{"GiB", unitDefinition{"GiB", 1073741824, 0, []string{"gibibyte"}}},
			{"TiB", unitDefinition{"TiB", 1099511627776, 0, []string{"tebibyte"}}},
			{"PiB", unitDefinition{"PiB", 1125899906842624, 0, []string{"pebibyte"}}},
			{"bit", unitDefinition{"bit", 0.125, 0, []string{"bits"}}},
			{"kbit", unitDefinition{"kbit", 125, 0, []string{"kilobit"}}},
			{"Mbit", unitDefinition{"Mbit", 125000, 0, []string{"megabit"}}},
			{"Gbit", unitDefinition{"Gbit", 125000000, 0, []string{"gigabit"}}},
			{"Tbit", unitDefinition{"Tbit", 125000000000, 0, []string{"terabit"}}},
		},
	},
	{
		name: "length", base: "m", affine: false,
		units: []unitEntry{
			{"mm", unitDefinition{"mm", 0.001, 0, []string{"millimeter", "millimetre"}}},
			{"cm", unitDefinition{"cm", 0.01, 0, []string{"centimeter", "centimetre"}}},
			{"m", unitDefinition{"m", 1, 0, []string{"meter", "metre", "meters", "metres"}}},
			{"km", unitDefinition{"km", 1000, 0, []string{"kilometer", "kilometre"}}},
			{"in", unitDefinition{"in", 0.0254, 0, []string{"inch", "inches"}}},
			{"ft", unitDefinition{"ft", 0.3048, 0, []string{"foot", "feet"}}},
			{"yd", unitDefinition{"yd", 0.9144, 0, []string{"yard", "yards"}}},
			{"mi", unitDefinition{"mi", 1609.344, 0, []string{"mile", "miles"}}},
			{"nmi", unitDefinition{"nmi", 1852, 0, []string{"nautical mile", "nauticalmile"}}},
		},
	},
	{
		name: "mass", base: "kg", affine: false,
		units: []unitEntry{
			{"mg", unitDefinition{"mg", 0.000001, 0, []string{"milligram"}}},
			{"g", unitDefinition{"g", 0.001, 0, []string{"gram"}}},
			{"kg", unitDefinition{"kg", 1, 0, []string{"kilogram"}}},
			{"t", unitDefinition{"t", 1000, 0, []string{"tonne", "ton"}}},
			{"oz", unitDefinition{"oz", 0.028349523125, 0, []string{"ounce", "ounces"}}},
			{"lb", unitDefinition{"lb", 0.45359237, 0, []string{"pound", "pounds", "lbs"}}},
			{"st", unitDefinition{"st", 6.35029318, 0, []string{"stone", "stones"}}},
		},
	},
	{
		name: "temperature", base: "K", affine: true,
		units: []unitEntry{
			{"C", unitDefinition{"C", 1, 273.15, []string{"celsius", "centigrade"}}},
			{"F", unitDefinition{"F", 5.0 / 9.0, 273.15 - 32*5.0/9.0, []string{"fahrenheit"}}},
			{"K", unitDefinition{"K", 1, 0, []string{"kelvin"}}},
		},
	},
	{
		name: "volume", base: "l", affine: false,
		units: []unitEntry{
			{"ml", unitDefinition{"ml", 0.001, 0, []string{"milliliter"}}},
			{"l", unitDefinition{"l", 1, 0, []string{"liter", "litre"}}},
			{"m3", unitDefinition{"m3", 1000, 0, []string{"cubic meter", "cubic metre"}}},
			{"tsp", unitDefinition{"tsp", 0.00492892159375, 0, []string{"teaspoon"}}},
			{"tbsp", unitDefinition{"tbsp", 0.01478676478125, 0, []string{"tablespoon"}}},
			{"fl oz", unitDefinition{"fl oz", 0.0295735295625, 0, []string{"fluid ounce", "fluid oz", "floz"}}},
			{"cup", unitDefinition{"cup", 0.2365882365, 0, []string{"cups"}}},
			{"pt", unitDefinition{"pt", 0.473176473, 0, []string{"pint"}}},
			{"qt", unitDefinition{"qt", 0.946352946, 0, []string{"quart"}}},
			{"gal", unitDefinition{"gal", 3.785411784, 0, []string{"gallon"}}},
			{"gal (imperial)", unitDefinition{"gal (imperial)", 4.54609, 0, []string{"imperial gallon", "imperial gal", "uk gal", "imp gal"}}},
		},
	},
	{
		name: "area", base: "m2", affine: false,
		units: []unitEntry{
			{"m2", unitDefinition{"m2", 1, 0, []string{"square meter", "square metre"}}},
			{"km2", unitDefinition{"km2", 1000000, 0, []string{"square kilometer"}}},
			{"ha", unitDefinition{"ha", 10000, 0, []string{"hectare"}}},
			{"ft2", unitDefinition{"ft2", 0.09290304, 0, []string{"square foot", "square feet", "sq ft"}}},
			{"acre", unitDefinition{"acre", 4046.8564224, 0, []string{"acres"}}},
			{"mi2", unitDefinition{"mi2", 2589988.110336, 0, []string{"square mile"}}},
		},
	},
	{
		name: "time", base: "s", affine: false,
		units: []unitEntry{
			{"ms", unitDefinition{"ms", 0.001, 0, []string{"millisecond"}}},
			{"s", unitDefinition{"s", 1, 0, []string{"second", "seconds", "sec"}}},
			{"min", unitDefinition{"min", 60, 0, []string{"minute", "minutes"}}},
			{"h", unitDefinition{"h", 3600, 0, []string{"hour", "hours", "hr"}}},
			{"day", unitDefinition{"day", 86400, 0, []string{"days"}}},
			{"week", unitDefinition{"week", 604800, 0, []string{"weeks"}}},
			{"year", unitDefinition{"year", 31536000, 0, []string{"years"}}},
		},
	},
	{
		name: "speed", base: "m/s", affine: false,
		units: []unitEntry{
			{"m/s", unitDefinition{"m/s", 1, 0, []string{"meters per second", "metres per second"}}},
			{"km/h", unitDefinition{"km/h", 0.2777777777777778, 0, []string{"kph", "kmh"}}},
			{"mph", unitDefinition{"mph", 0.44704, 0, []string{"miles per hour"}}},
			{"knot", unitDefinition{"knot", 0.5144444444444445, 0, []string{"knots"}}},
		},
	},
	{
		name: "data transfer rate", base: "bit/s", affine: false,
		units: []unitEntry{
			{"bit/s", unitDefinition{"bit/s", 1, 0, []string{"bits per second"}}},
			{"kbit/s", unitDefinition{"kbit/s", 1000, 0, []string{"kilobits per second"}}},
			{"Mbit/s", unitDefinition{"Mbit/s", 1000000, 0, []string{"megabits per second"}}},
			{"Gbit/s", unitDefinition{"Gbit/s", 1000000000, 0, []string{"gigabits per second"}}},
			{"B/s", unitDefinition{"B/s", 8, 0, []string{"bytes per second"}}},
			{"kB/s", unitDefinition{"kB/s", 8000, 0, []string{"kilobytes per second"}}},
			{"MB/s", unitDefinition{"MB/s", 8000000, 0, []string{"megabytes per second"}}},
		},
	},
	{
		name: "energy", base: "J", affine: false,
		units: []unitEntry{
			{"J", unitDefinition{"J", 1, 0, []string{"joule", "joules"}}},
			{"kJ", unitDefinition{"kJ", 1000, 0, []string{"kilojoule"}}},
			{"Wh", unitDefinition{"Wh", 3600, 0, []string{"watt hour", "watthour", "watt-hour"}}},
			{"kWh", unitDefinition{"kWh", 3600000, 0, []string{"kilowatt hour", "kilowatt-hour"}}},
			{"cal", unitDefinition{"cal", 4.184, 0, []string{"calorie", "calories"}}},
			{"kcal", unitDefinition{"kcal", 4184, 0, []string{"kilocalorie"}}},
		},
	},
	{
		name: "power", base: "W", affine: false,
		units: []unitEntry{
			{"W", unitDefinition{"W", 1, 0, []string{"watt", "watts"}}},
			{"kW", unitDefinition{"kW", 1000, 0, []string{"kilowatt"}}},
			{"MW", unitDefinition{"MW", 1000000, 0, []string{"megawatt"}}},
			{"hp", unitDefinition{"hp", 745.69987158227022, 0, []string{"horsepower"}}},
		},
	},
	{
		name: "pressure", base: "Pa", affine: false,
		units: []unitEntry{
			{"Pa", unitDefinition{"Pa", 1, 0, []string{"pascal", "pascals"}}},
			{"kPa", unitDefinition{"kPa", 1000, 0, []string{"kilopascal"}}},
			{"bar", unitDefinition{"bar", 100000, 0, []string{}}},
			{"atm", unitDefinition{"atm", 101325, 0, []string{"atmosphere", "atmospheres"}}},
			{"psi", unitDefinition{"psi", 6894.757293168361, 0, []string{"pound per square inch"}}},
			{"mmHg", unitDefinition{"mmHg", 133.322387415, 0, []string{"millimeter of mercury", "millimetre of mercury"}}},
		},
	},
	{
		name: "angle", base: "rad", affine: false,
		units: []unitEntry{
			{"deg", unitDefinition{"deg", math.Pi / 180, 0, []string{"degree", "degrees"}}},
			{"rad", unitDefinition{"rad", 1, 0, []string{"radian", "radians"}}},
			{"grad", unitDefinition{"grad", math.Pi / 200, 0, []string{"gradian", "gradians", "gon"}}},
		},
	},
}

// unitLookup maps every canonical unit name and alias to its resolved unit.
var unitLookup = buildUnitLookup()

func buildUnitLookup() map[string]resolvedUnit {
	lookup := make(map[string]resolvedUnit)
	for i := range unitCategories {
		category := &unitCategories[i]
		for j := range category.units {
			unit := &category.units[j].def
			resolved := resolvedUnit{category: category, unit: unit}
			lookup[normalizeUnitName(category.units[j].key)] = resolved
			for _, alias := range unit.aliases {
				lookup[normalizeUnitName(alias)] = resolved
			}
		}
	}
	return lookup
}

// convertUnitsToolParams is the JSON schema of the convert_units tool.
var convertUnitsToolParams = map[string]any{
	"type":     "object",
	"required": []string{"value", "from", "to"},
	"properties": map[string]any{
		"value": map[string]any{"type": "number", "description": "The magnitude to convert."},
		"from":  map[string]any{"type": "string", "description": "The source unit."},
		"to":    map[string]any{"type": "string", "description": "The target unit."},
	},
}

// normalizeUnitName trims, lowercases and collapses whitespace of a unit
// name so lookups are case- and spacing-insensitive.
func normalizeUnitName(raw string) string {
	return strings.Join(strings.Fields(strings.ToLower(raw)), " ")
}

// listUnitNames returns the canonical unit keys of a category, comma-joined.
func listUnitNames(category *unitCategory) string {
	names := make([]string, 0, len(category.units))
	for _, entry := range category.units {
		names = append(names, entry.key)
	}
	return strings.Join(names, ", ")
}

// listAllUnits returns every category with its units, one per line.
func listAllUnits() string {
	lines := make([]string, 0, len(unitCategories))
	for i := range unitCategories {
		lines = append(lines, unitCategories[i].name+": "+listUnitNames(&unitCategories[i]))
	}
	return strings.Join(lines, "\n")
}

// resolveUnit looks rawName up in the lookup. When category is non-nil and
// the unit is unknown, the error lists only that category's units.
func resolveUnit(rawName string, category *unitCategory) (resolvedUnit, error) {
	resolved, ok := unitLookup[normalizeUnitName(rawName)]
	if !ok {
		supported := ""
		if category != nil {
			supported = category.name + ": " + listUnitNames(category)
		} else {
			supported = listAllUnits()
		}
		return resolvedUnit{}, toolErr("conversion_error", fmt.Sprintf("Unknown unit \"%s\". Supported units:\n%s", rawName, supported))
	}
	return resolved, nil
}

// toCanonical converts value expressed in unit to the category canonical
// base.
func toCanonical(unit *unitDefinition, value float64) float64 {
	return value*unit.factor + unit.offset
}

// fromCanonical converts a canonical-base value into unit.
func fromCanonical(unit *unitDefinition, value float64) float64 {
	return (value - unit.offset) / unit.factor
}

// affineFormula renders the temperature conversion identity of the form
// "F = (C × 1.8) + 32".
func affineFormula(from, to *unitDefinition, gain float64) string {
	intercept := (from.offset - to.offset) / to.factor
	interceptText := "- " + formatNumber(-intercept)
	if intercept >= 0 {
		interceptText = "+ " + formatNumber(intercept)
	}
	return fmt.Sprintf("%s = (%s × %s) %s", to.display, from.display, formatNumber(gain), interceptText)
}

// executeConvertUnits implements the convert_units tool: it resolves both
// units, converts through the canonical base and returns the conversion line
// plus formula and canonical-base steps so the model can trace the result.
func executeConvertUnits(args map[string]any) (string, error) {
	value, ok := numberArg(args, "value")
	if !ok {
		return "", toolErr("invalid_args", "value is required")
	}
	if !isFinite(value) {
		return "", toolErr("invalid_args", fmt.Sprintf("value must be finite; got %v.", value))
	}
	fromRaw, ok := stringArg(args, "from")
	if !ok {
		return "", toolErr("invalid_args", "from is required")
	}
	toRaw, ok := stringArg(args, "to")
	if !ok {
		return "", toolErr("invalid_args", "to is required")
	}

	from, err := resolveUnit(fromRaw, nil)
	if err != nil {
		return "", err
	}
	to, err := resolveUnit(toRaw, from.category)
	if err != nil {
		return "", err
	}
	if from.category.name != to.category.name {
		return "", toolErr("conversion_error", fmt.Sprintf(
			"Cannot convert between %s and %s: %s is a %s unit and %s is a %s unit.",
			from.category.name, to.category.name, from.unit.display, from.category.name, to.unit.display, to.category.name))
	}

	category := from.category
	canonicalValue := toCanonical(from.unit, value)
	result := fromCanonical(to.unit, canonicalValue)
	gain := from.unit.factor / to.unit.factor
	var formula string
	if category.affine {
		formula = affineFormula(from.unit, to.unit, gain)
	} else {
		formula = fmt.Sprintf("%s = %s × %s", to.unit.display, from.unit.display, formatNumber(gain))
	}
	steps := []string{
		fmt.Sprintf("%s %s = %s %s (convert to the %s canonical base for %s)",
			formatNumber(value), from.unit.display, formatNumber(canonicalValue), category.base, category.base, category.name),
		fmt.Sprintf("%s %s = %s %s (convert to the target unit)",
			formatNumber(canonicalValue), category.base, formatNumber(result), to.unit.display),
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("%s %s = %s %s", formatNumber(value), from.unit.display, formatNumber(result), to.unit.display))
	sb.WriteString("\nFormula: " + formula)
	sb.WriteString("\nSteps:")
	for _, step := range steps {
		sb.WriteString("\n- " + step)
	}
	return sb.String(), nil
}

// formatNumber renders a conversion value in the extension's style: plain
// locale-formatted integers for safe integers, otherwise up to 12
// significant digits with at most 12 fraction digits, and 0 below 1e-12.
func formatNumber(value float64) string {
	if value == 0 {
		return "0"
	}
	if isSafeInteger(value) {
		return commaFormat(int64(value))
	}
	rounded := toPrecision(value, 12)
	if math.Abs(rounded) < 1e-12 {
		return "0"
	}
	return formatDecimal(rounded)
}

// isSafeInteger reports whether value is an integer exactly representable in
// the double range (mirrors Number.isSafeInteger).
func isSafeInteger(value float64) bool {
	return value >= -9007199254740991 && value <= 9007199254740991 && math.Trunc(value) == value
}

// commaFormat renders an integer with thousands separators.
func commaFormat(v int64) string {
	digits := strconv.FormatInt(v, 10)
	negative := false
	if v < 0 {
		negative = true
		digits = digits[1:]
	}
	s := commaFormatRaw(digits)
	if negative {
		return "-" + s
	}
	return s
}

// toPrecision rounds value to digits significant digits.
func toPrecision(value float64, digits int) float64 {
	s := strconv.FormatFloat(value, 'e', digits-1, 64)
	f, _ := strconv.ParseFloat(s, 64)
	return f
}

// formatDecimal renders value with at most 12 fraction digits and thousands
// separators on the integer part, without trailing zeros.
func formatDecimal(value float64) string {
	s := strconv.FormatFloat(math.Abs(value), 'f', 12, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	// Insert thousands separators into the integer part.
	if dot := strings.IndexByte(s, '.'); dot >= 0 {
		s = commaFormatRaw(s[:dot]) + s[dot:]
	} else {
		s = commaFormatRaw(s)
	}
	if math.Signbit(value) {
		return "-" + s
	}
	return s
}

// commaFormatRaw inserts thousands separators into a non-negative integer
// digit string.
func commaFormatRaw(digits string) string {
	var sb strings.Builder
	for i := 0; i < len(digits); i++ {
		if i > 0 && (len(digits)-i)%3 == 0 {
			sb.WriteByte(',')
		}
		sb.WriteByte(digits[i])
	}
	return sb.String()
}
