package driver

import (
	"math"
	"strings"
	"testing"
	"time"
)

func TestNormalize(t *testing.T) {
	cases := []struct {
		in     any
		dbType string
		want   any
	}{
		{nil, "INT", nil},
		{int64(42), "INTEGER", int64(42)},
		{int64(1) << 60, "BIGINT", "1152921504606846976"},
		{int64(-1) << 60, "BIGINT", "-1152921504606846976"},
		{int64(5), "DECIMAL(10,2)", "5"},
		{12.5, "NUMERIC", "12.5"},
		{0.1, "REAL", 0.1},
		{math.NaN(), "REAL", "NaN"},
		{"中文", "VARCHAR", "中文"},
		{true, "BIT", true},
		{uint64(math.MaxUint64), "", "18446744073709551615"},
	}
	for _, c := range cases {
		if got := Normalize(c.in, c.dbType); got != c.want {
			t.Errorf("Normalize(%v, %q) = %#v, want %#v", c.in, c.dbType, got, c.want)
		}
	}
}

func TestNormalizeBlob(t *testing.T) {
	b := make([]byte, 40)
	for i := range b {
		b[i] = byte(i)
	}
	got, ok := Normalize(b, "BLOB").(Blob)
	if !ok || got.Len != 40 || len(got.Hex) != 64 || !strings.HasPrefix(got.Hex, "000102") || got.Type != "blob" {
		t.Fatalf("blob: %#v", got)
	}
	small := Normalize([]byte{0xAB}, "").(Blob)
	if small.Hex != "AB" || small.Len != 1 {
		t.Fatalf("small blob: %#v", small)
	}
}

func TestFormatTime(t *testing.T) {
	ts := time.Date(2024, 3, 5, 13, 4, 5, 120_000_000, time.UTC)
	if got := FormatTime(ts, "DATETIME"); got != "2024-03-05 13:04:05.120" {
		t.Errorf("datetime: %s", got)
	}
	if got := FormatTime(ts, "DATE"); got != "2024-03-05" {
		t.Errorf("date: %s", got)
	}
	fine := time.Date(2024, 3, 5, 13, 4, 5, 123_456_700, time.UTC)
	if got := FormatTime(fine, "DATETIME2"); got != "2024-03-05 13:04:05.1234567" {
		t.Errorf("datetime2: %s", got)
	}
	off := time.Date(2024, 3, 5, 13, 4, 5, 0, time.FixedZone("", 8*3600))
	if got := FormatTime(off, "DATETIMEOFFSET"); got != "2024-03-05 13:04:05.000 +08:00" {
		t.Errorf("offset: %s", got)
	}
}
