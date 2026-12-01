package exporter

import "testing"

func TestParseLineClassifiesEntriesWithoutHighCardinalityFields(t *testing.T) {
	tests := []struct {
		name        string
		line        string
		wantCache   string
		wantResult  string
		wantBytes   uint64
		wantOutcome string
	}{
		{
			name:        "steam hit",
			line:        sampleLine("steam", "HIT", "4096"),
			wantCache:   "steam",
			wantResult:  "hit",
			wantBytes:   4096,
			wantOutcome: "processed",
		},
		{
			name:        "unknown cache buckets into other",
			line:        sampleLine("custom-cache-name", "MISS", "17"),
			wantCache:   "other",
			wantResult:  "miss",
			wantBytes:   17,
			wantOutcome: "processed",
		},
		{
			name:        "loopback cache is ignored",
			line:        sampleLine("127.0.0.1", "HIT", "17"),
			wantOutcome: "ignored",
		},
		{
			name:        "special referrer is ignored",
			line:        sampleLineWithReferer("steam", "HIT", "17", skipReferer),
			wantOutcome: "ignored",
		},
		{
			name:        "malformed byte count",
			line:        sampleLine("steam", "HIT", "-"),
			wantOutcome: "parse_error",
		},
		{
			name:        "malformed steam request",
			line:        "steam 192.168.1.25 - - - - [01/Dec/2026:01:02:03 -0500] \"GET /depot2/123 HTTP/1.1\" 200 17 \"-\" \"agent\" HIT \"cache\" \"-\"",
			wantOutcome: "parse_error",
		},
		{
			name:        "malformed field count",
			line:        "steam 192.168.1.25",
			wantOutcome: "parse_error",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseLine(tt.line)
			if got.cache != tt.wantCache || got.result != tt.wantResult || got.bytes != tt.wantBytes || got.outcome != tt.wantOutcome {
				t.Fatalf("parseLine() = %#v; want cache=%q result=%q bytes=%d outcome=%q",
					got, tt.wantCache, tt.wantResult, tt.wantBytes, tt.wantOutcome)
			}
		})
	}
}

func sampleLine(cache, upstream, bodyBytes string) string {
	return sampleLineWithReferer(cache, upstream, bodyBytes, "-")
}

func sampleLineWithReferer(cache, upstream, bodyBytes, referer string) string {
	return cache + ` 192.168.1.25 - - - - [01/Dec/2026:01:02:03 -0500] "GET /depot/123/chunk HTTP/1.1" 200 ` +
		bodyBytes + ` "` + referer + `" "a user agent" ` + upstream + ` "cache.example" "-"`
}
