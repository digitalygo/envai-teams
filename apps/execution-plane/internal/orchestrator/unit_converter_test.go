package orchestrator

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// The expected values are golden outputs of the reference
// exact_unit-converter extension (the TypeScript converter), generated with
// Node.

func TestConvertUnitsFullContent(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		value float64
		from  string
		to    string
		want  string
	}{
		{
			"data size", 1, "MiB", "MB",
			"1 MiB = 1.048576 MB\n" +
				"Formula: MB = MiB × 1.048576\n" +
				"Steps:\n" +
				"- 1 MiB = 1,048,576 B (convert to the B canonical base for data size)\n" +
				"- 1,048,576 B = 1.048576 MB (convert to the target unit)",
		},
		{
			"length", 1, "mi", "km",
			"1 mi = 1.609344 km\n" +
				"Formula: km = mi × 1.609344\n" +
				"Steps:\n" +
				"- 1 mi = 1,609.344 m (convert to the m canonical base for length)\n" +
				"- 1,609.344 m = 1.609344 km (convert to the target unit)",
		},
		{
			"mass", 1, "kg", "lb",
			"1 kg = 2.20462262185 lb\n" +
				"Formula: lb = kg × 2.20462262185\n" +
				"Steps:\n" +
				"- 1 kg = 1 kg (convert to the kg canonical base for mass)\n" +
				"- 1 kg = 2.20462262185 lb (convert to the target unit)",
		},
		{
			"mass via canonical", 16, "oz", "lb",
			"16 oz = 1 lb\n" +
				"Formula: lb = oz × 0.0625\n" +
				"Steps:\n" +
				"- 16 oz = 0.45359237 kg (convert to the kg canonical base for mass)\n" +
				"- 0.45359237 kg = 1 lb (convert to the target unit)",
		},
		{
			"temperature affine", 100, "C", "F",
			"100 C = 212 F\n" +
				"Formula: F = (C × 1.8) + 32\n" +
				"Steps:\n" +
				"- 100 C = 373.15 K (convert to the K canonical base for temperature)\n" +
				"- 373.15 K = 212 F (convert to the target unit)",
		},
		{
			"temperature zero", 0, "C", "F",
			"0 C = 32 F\n" +
				"Formula: F = (C × 1.8) + 32\n" +
				"Steps:\n" +
				"- 0 C = 273.15 K (convert to the K canonical base for temperature)\n" +
				"- 273.15 K = 32 F (convert to the target unit)",
		},
		{
			"temperature negative", -40, "C", "F",
			"-40 C = -40 F\n" +
				"Formula: F = (C × 1.8) + 32\n" +
				"Steps:\n" +
				"- -40 C = 233.15 K (convert to the K canonical base for temperature)\n" +
				"- 233.15 K = -40 F (convert to the target unit)",
		},
		{
			"temperature reverse", 300, "K", "C",
			"300 K = 26.85 C\n" +
				"Formula: C = (K × 1) - 273.15\n" +
				"Steps:\n" +
				"- 300 K = 300 K (convert to the K canonical base for temperature)\n" +
				"- 300 K = 26.85 C (convert to the target unit)",
		},
		{
			"temperature body", 98.6, "F", "K",
			"98.6 F = 310.15 K\n" +
				"Formula: K = (F × 0.555555555556) + 255.372222222\n" +
				"Steps:\n" +
				"- 98.6 F = 310.15 K (convert to the K canonical base for temperature)\n" +
				"- 310.15 K = 310.15 K (convert to the target unit)",
		},
		{
			"volume", 1, "gal", "l",
			"1 gal = 3.785411784 l\n" +
				"Formula: l = gal × 3.785411784\n" +
				"Steps:\n" +
				"- 1 gal = 3.785411784 l (convert to the l canonical base for volume)\n" +
				"- 3.785411784 l = 3.785411784 l (convert to the target unit)",
		},
		{
			"area", 1, "acre", "m2",
			"1 acre = 4,046.8564224 m2\n" +
				"Formula: m2 = acre × 4,046.8564224\n" +
				"Steps:\n" +
				"- 1 acre = 4,046.8564224 m2 (convert to the m2 canonical base for area)\n" +
				"- 4,046.8564224 m2 = 4,046.8564224 m2 (convert to the target unit)",
		},
		{
			"time", 2, "h", "min",
			"2 h = 120 min\n" +
				"Formula: min = h × 60\n" +
				"Steps:\n" +
				"- 2 h = 7,200 s (convert to the s canonical base for time)\n" +
				"- 7,200 s = 120 min (convert to the target unit)",
		},
		{
			"speed", 100, "km/h", "mph",
			"100 km/h = 62.1371192237 mph\n" +
				"Formula: mph = km/h × 0.621371192237\n" +
				"Steps:\n" +
				"- 100 km/h = 27.7777777778 m/s (convert to the m/s canonical base for speed)\n" +
				"- 27.7777777778 m/s = 62.1371192237 mph (convert to the target unit)",
		},
		{
			"data transfer rate", 1, "MB/s", "Mbit/s",
			"1 MB/s = 8 Mbit/s\n" +
				"Formula: Mbit/s = MB/s × 8\n" +
				"Steps:\n" +
				"- 1 MB/s = 8,000,000 bit/s (convert to the bit/s canonical base for data transfer rate)\n" +
				"- 8,000,000 bit/s = 8 Mbit/s (convert to the target unit)",
		},
		{
			"energy", 1, "kWh", "J",
			"1 kWh = 3,600,000 J\n" +
				"Formula: J = kWh × 3,600,000\n" +
				"Steps:\n" +
				"- 1 kWh = 3,600,000 J (convert to the J canonical base for energy)\n" +
				"- 3,600,000 J = 3,600,000 J (convert to the target unit)",
		},
		{
			"power", 1, "hp", "kW",
			"1 hp = 0.745699871582 kW\n" +
				"Formula: kW = hp × 0.745699871582\n" +
				"Steps:\n" +
				"- 1 hp = 745.699871582 W (convert to the W canonical base for power)\n" +
				"- 745.699871582 W = 0.745699871582 kW (convert to the target unit)",
		},
		{
			"pressure", 1, "bar", "kPa",
			"1 bar = 100 kPa\n" +
				"Formula: kPa = bar × 100\n" +
				"Steps:\n" +
				"- 1 bar = 100,000 Pa (convert to the Pa canonical base for pressure)\n" +
				"- 100,000 Pa = 100 kPa (convert to the target unit)",
		},
		{
			"angle", 180, "deg", "rad",
			"180 deg = 3.14159265359 rad\n" +
				"Formula: rad = deg × 0.01745329252\n" +
				"Steps:\n" +
				"- 180 deg = 3.14159265359 rad (convert to the rad canonical base for angle)\n" +
				"- 3.14159265359 rad = 3.14159265359 rad (convert to the target unit)",
		},
		{
			"zero value", 0, "m", "km",
			"0 m = 0 km\n" +
				"Formula: km = m × 0.001\n" +
				"Steps:\n" +
				"- 0 m = 0 m (convert to the m canonical base for length)\n" +
				"- 0 m = 0 km (convert to the target unit)",
		},
	}
	for _, tt := range cases {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := executeConvertUnits(map[string]any{"value": tt.value, "from": tt.from, "to": tt.to})
			if err != nil {
				t.Fatalf("convert(%v %s -> %s) error = %v", tt.value, tt.from, tt.to, err)
			}
			if got != tt.want {
				t.Errorf("convert(%v %s -> %s) =\n%s\nwant:\n%s", tt.value, tt.from, tt.to, got, tt.want)
			}
		})
	}
}

func TestConvertUnitsLines(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		value float64
		from  string
		to    string
		want  string
	}{
		{"kibibyte to kilobyte", 1024, "KiB", "kB", "1,024 KiB = 1,048.576 kB"},
		{"gigabyte to gibibyte", 1, "GB", "GiB", "1 GB = 0.931322574615 GiB"},
		{"bit to byte", 1, "bit", "B", "1 bit = 0.125 B"},
		{"bits to bytes", 8, "bit", "B", "8 bit = 1 B"},
		{"centimeter to inch", 2.5, "cm", "in", "2.5 cm = 0.984251968504 in"},
		{"foot to meter", 1, "ft", "m", "1 ft = 0.3048 m"},
		{"feet to miles", 5280, "ft", "mi", "5,280 ft = 1 mi"},
		{"nautical mile", 1, "nmi", "km", "1 nmi = 1.852 km"},
		{"meters to yards", 100, "m", "yards", "100 m = 109.361329834 yd"},
		{"gram to pound", 453.59237, "g", "lb", "453.59237 g = 1 lb"},
		{"ounce to gram", 1, "oz", "g", "1 oz = 28.349523125 g"},
		{"stone to kg", 1, "stone", "kg", "1 st = 6.35029318 kg"},
		{"tonne to kg", 1, "tonne", "kg", "1 t = 1,000 kg"},
		{"fahrenheit to celsius", 212, "F", "C", "212 F = 100 C"},
		{"celsius to kelvin", 0, "C", "K", "0 C = 273.15 K"},
		{"negative fahrenheit", -40, "F", "C", "-40 F = -40 C"},
		{"liter to gallon", 1, "l", "gal", "1 l = 0.264172052358 gal"},
		{"liters to gallon exact", 3.785411784, "l", "gal", "3.785411784 l = 1 gal"},
		{"tablespoon to ml", 2, "tbsp", "ml", "2 tbsp = 29.5735295625 ml"},
		{"cup to ml", 1, "cup", "ml", "1 cup = 236.5882365 ml"},
		{"cubic meter to liter", 1, "m3", "l", "1 m3 = 1,000 l"},
		{"fluid ounce to ml", 1, "fl oz", "ml", "1 fl oz = 29.5735295625 ml"},
		{"hectare to acre", 1, "ha", "acre", "1 ha = 2.47105381467 acre"},
		{"square km to hectare", 1, "km2", "ha", "1 km2 = 100 ha"},
		{"square meter to square foot", 100, "m2", "ft2", "100 m2 = 1,076.39104167 ft2"},
		{"day to hour", 1, "day", "h", "1 day = 24 h"},
		{"week to days", 1, "week", "days", "1 week = 7 day"},
		{"year to days", 1, "year", "day", "1 year = 365 day"},
		{"year to seconds", 1, "year", "s", "1 year = 31,536,000 s"},
		{"mph to kmh", 60, "mph", "km/h", "60 mph = 96.56064 km/h"},
		{"m/s to kmh", 10, "m/s", "km/h", "10 m/s = 36 km/h"},
		{"knot to kmh", 1, "knot", "km/h", "1 knot = 1.852 km/h"},
		{"megabit per second to MB/s", 100, "Mbit/s", "MB/s", "100 Mbit/s = 12.5 MB/s"},
		{"calorie to kilojoule", 100, "cal", "kJ", "100 cal = 0.4184 kJ"},
		{"calorie to joule", 1, "cal", "J", "1 cal = 4.184 J"},
		{"watt-hour to kWh", 3600, "Wh", "kWh", "3,600 Wh = 3.6 kWh"},
		{"watt to hp", 100, "W", "hp", "100 W = 0.13410220896 hp"},
		{"megawatt to kW", 2, "MW", "kW", "2 MW = 2,000 kW"},
		{"atmosphere to pascal", 1, "atm", "Pa", "1 atm = 101,325 Pa"},
		{"psi to bar", 14.7, "psi", "bar", "14.7 psi = 1.0135293221 bar"},
		{"mmHg to atm", 760, "mmHg", "atm", "760 mmHg = 1.00000014247 atm"},
		{"radian to degree", 1, "rad", "deg", "1 rad = 57.2957795131 deg"},
		{"gradian to degree", 200, "grad", "deg", "200 grad = 180 deg"},
		{"gradian to radian", 1, "grad", "rad", "1 grad = 0.015707963268 rad"},
		{"bytes to GB", 1234567890, "B", "GB", "1,234,567,890 B = 1.23456789 GB"},
		{"tiny meter to mm", 0.000001, "m", "mm", "0.000001 m = 0.001 mm"},
		{"km to miles", 1234.5678, "km", "mi", "1,234.5678 km = 767.124865784 mi"},
		{"lb to kg", 1, "lb", "kg", "1 lb = 0.45359237 kg"},
		{"lb to kg float", 2.2, "lb", "kg", "2.2 lb = 0.997903214 kg"},
		{"mile to meters", 1, "mi", "m", "1 mi = 1,609.344 m"},
		{"inches to feet", 12, "in", "ft", "12 in = 1 ft"},
		{"feet to yards", 3, "ft", "yd", "3 ft = 1 yd"},
		{"quart to liter", 1.5, "qt", "l", "1.5 qt = 1.419529419 l"},
		{"pint to liter", 2, "pt", "l", "2 pt = 0.946352946 l"},
		{"teaspoon to ml", 1, "tsp", "ml", "1 tsp = 4.92892159375 ml"},
		{"pint to gallon", 2, "pt", "gal", "2 pt = 0.25 gal"},
		{"identity", 1, "m", "m", "1 m = 1 m"},
	}
	for _, tt := range cases {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := executeConvertUnits(map[string]any{"value": tt.value, "from": tt.from, "to": tt.to})
			if err != nil {
				t.Fatalf("convert(%v %s -> %s) error = %v", tt.value, tt.from, tt.to, err)
			}
			if !strings.HasPrefix(got, tt.want+"\n") {
				t.Errorf("convert(%v %s -> %s) first line = %q, want %q", tt.value, tt.from, tt.to, firstLine(got), tt.want)
			}
			if !strings.Contains(got, "\nFormula: ") || !strings.Contains(got, "\nSteps:\n- ") {
				t.Errorf("convert(%v %s -> %s) = %q, want Formula and Steps sections", tt.value, tt.from, tt.to, got)
			}
		})
	}
}

func TestConvertUnitsAliases(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		from string
		to   string
		want string
	}{
		{"singular aliases", "meter", "kilometer", "1 m = 0.001 km"},
		{"plural alias of source", "Meters", "km", "1 m = 0.001 km"},
		{"alias with spaces", "floz", "ml", "1 fl oz = 29.5735295625 ml"},
		{"imperial gallon alias", "uk gal", "l", "1 gal (imperial) = 4.54609 l"},
		{"imperial gallon canonical", "gal (imperial)", "l", "1 gal (imperial) = 4.54609 l"},
		{"celsius alias affine", "celsius", "fahrenheit", "1 C = 33.8 F"},
		{"percent alias", "pounds", "kg", "1 lb = 0.45359237 kg"},
	}
	for _, tt := range cases {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := executeConvertUnits(map[string]any{"value": 1.0, "from": tt.from, "to": tt.to})
			if err != nil {
				t.Fatalf("convert(%s -> %s) error = %v", tt.from, tt.to, err)
			}
			if !strings.HasPrefix(got, tt.want+"\n") {
				t.Errorf("convert(%s -> %s) first line = %q, want %q", tt.from, tt.to, firstLine(got), tt.want)
			}
		})
	}
}

func TestConvertUnitsErrors(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		value float64
		from  string
		to    string
		want  string
	}{
		{
			"cross category", 1, "kbit", "kbit/s",
			"Cannot convert between data size and data transfer rate: kbit is a data size unit and kbit/s is a data transfer rate unit.",
		},
		{
			"unknown from lists all", 1, "furlong", "m",
			"Unknown unit \"furlong\". Supported units:\ndata size: B, kB, MB, GB, TB, PB, KiB, MiB, GiB, TiB, PiB, bit, kbit, Mbit, Gbit, Tbit\nlength: mm, cm, m, km, in, ft, yd, mi, nmi\nmass: mg, g, kg, t, oz, lb, st\ntemperature: C, F, K\nvolume: ml, l, m3, tsp, tbsp, fl oz, cup, pt, qt, gal, gal (imperial)\narea: m2, km2, ha, ft2, acre, mi2\ntime: ms, s, min, h, day, week, year\nspeed: m/s, km/h, mph, knot\ndata transfer rate: bit/s, kbit/s, Mbit/s, Gbit/s, B/s, kB/s, MB/s\nenergy: J, kJ, Wh, kWh, cal, kcal\npower: W, kW, MW, hp\npressure: Pa, kPa, bar, atm, psi, mmHg\nangle: deg, rad, grad",
		},
		{
			"unknown to lists only the from category", 1, "m", "furlong",
			"Unknown unit \"furlong\". Supported units:\nlength: mm, cm, m, km, in, ft, yd, mi, nmi",
		},
		{
			"unknown unit in the from position of a cross lookup", 1, "Gbit/s", "GB/s",
			"Unknown unit \"GB/s\". Supported units:\ndata transfer rate: bit/s, kbit/s, Mbit/s, Gbit/s, B/s, kB/s, MB/s",
		},
		{
			"plural is not an alias", 1, "Meters", "KILOMETERS",
			"Unknown unit \"KILOMETERS\". Supported units:\nlength: mm, cm, m, km, in, ft, yd, mi, nmi",
		},
	}
	for _, tt := range cases {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := executeConvertUnits(map[string]any{"value": tt.value, "from": tt.from, "to": tt.to})
			if err == nil {
				t.Fatalf("convert(%v %s -> %s) = %q, want error", tt.value, tt.from, tt.to, got)
			}
			if err.Error() != tt.want {
				t.Errorf("convert(%v %s -> %s) error = %q, want %q", tt.value, tt.from, tt.to, err.Error(), tt.want)
			}
			var te *toolError
			if !errors.As(err, &te) || te.code != "conversion_error" {
				t.Errorf("convert(%v %s -> %s) error code = %v, want conversion_error", tt.value, tt.from, tt.to, err)
			}
		})
	}

	// Missing value argument maps to invalid_args.
	_, err := executeConvertUnits(map[string]any{"from": "m", "to": "km"})
	if err == nil || err.Error() != "value is required" {
		t.Errorf("missing value error = %v, want value is required", err)
	}
	var te *toolError
	if !errors.As(err, &te) || te.code != "invalid_args" {
		t.Errorf("missing value error code = %v, want invalid_args", err)
	}
}

func TestFormatNumber(t *testing.T) {
	t.Parallel()
	cases := []struct {
		value float64
		want  string
	}{
		{0, "0"},
		{1, "1"},
		{-1, "-1"},
		{1000000, "1,000,000"},
		{-1234567, "-1,234,567"},
		{1.048576, "1.048576"},
		{-123.456, "-123.456"},
		{1234.5678, "1,234.5678"},
		{0.000000001, "0.000000001"},
		{3.6, "3.6"},
		{0.5, "0.5"},
		{1000, "1,000"},
		{3600000, "3,600,000"},
	}
	for _, tt := range cases {
		tt := tt
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()
			if got := formatNumber(tt.value); got != tt.want {
				t.Errorf("formatNumber(%v) = %q, want %q", tt.value, got, tt.want)
			}
		})
	}
}

func TestConvertUnitsToolThroughSwitch(t *testing.T) {
	t.Parallel()
	rt := &Runtime{}
	content, kind, isError, usage := rt.executeSubagentTool(context.Background(), nil, nil, ToolCall{
		Name: "convert_units", Arguments: `{"value":1,"from":"mi","to":"km"}`,
	})
	if isError {
		t.Fatalf("convert_units errored: %s", content)
	}
	if !strings.HasPrefix(content, "1 mi = 1.609344 km\n") {
		t.Errorf("convert_units content = %q, want 1 mi = 1.609344 km", content)
	}
	if kind != ToolKindServer {
		t.Errorf("convert_units kind = %q, want server", kind)
	}
	if usage != nil {
		t.Errorf("convert_units usage = %v, want nil", usage)
	}

	// Cross-category error surfaces as a structured tool error.
	content, _, isError, _ = rt.executeSubagentTool(context.Background(), nil, nil, ToolCall{
		Name: "convert_units", Arguments: `{"value":1,"from":"m","to":"kg"}`,
	})
	if !isError || !strings.Contains(content, `"conversion_error"`) {
		t.Errorf("convert_units cross-category error = %q, want conversion_error", content)
	}
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
