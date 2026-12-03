package profiles

// builtinProfiles returns read-only profiles shipped with the application.
// They are intentionally generic: product-group profiles for "Честный ЗНАК"
// are not implemented.
func builtinProfiles() []Profile {
	gs1 := Profile{
		ID:      "gs1-generic",
		Name:    "GS1 DataMatrix (generic)",
		Kind:    KindGS1,
		Version: "1.0",
		Source:  "https://www.gs1.org/standards/barcodes",
		AIs:     genericAIs(),
		Builtin: true,
	}
	scanner := Profile{
		ID:         "scanner-default",
		Name:       "Default scanner (no framing)",
		Kind:       KindScanner,
		Version:    "1.0",
		Source:     "internal",
		Terminator: "none",
		Serial: SerialParams{
			Baud:        9600,
			DataBits:    8,
			Parity:      "N",
			StopBits:    1,
			FlowControl: "none",
		},
		Builtin: true,
	}
	return []Profile{scanner, gs1}
}
