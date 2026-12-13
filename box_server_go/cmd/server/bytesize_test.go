package main

import "testing"

func TestByteSizeSet(t *testing.T) {
	cases := []struct {
		in      string
		want    int64
		wantErr bool
	}{
		{"0", 0, false},
		{"1024", 1024, false},
		{"10K", 10 * 1024, false},
		{"10k", 10 * 1024, false},
		{"10KB", 10 * 1024, false},
		{"10Ki", 10 * 1024, false},
		{"4M", 4 * 1024 * 1024, false},
		{"10G", 10 * 1024 * 1024 * 1024, false},
		{"10GB", 10 * 1024 * 1024 * 1024, false},
		{"10GiB", 10 * 1024 * 1024 * 1024, false},
		{"1.5M", 1024 * 1024 * 3 / 2, false},
		{"  5M  ", 5 * 1024 * 1024, false},
		{"", 0, true},
		{"B", 0, true},
		{"K", 0, true},
		{"-1", 0, true},
		{"abc", 0, true},
		{"10X", 0, true}, // unknown suffix isn't stripped, ParseFloat fails on "10X"
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			var b byteSize
			err := b.Set(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got value %d", tc.in, b.Value)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if b.Value != tc.want {
				t.Errorf("got %d, want %d", b.Value, tc.want)
			}
		})
	}
}

func TestByteSizeString(t *testing.T) {
	var b byteSize
	if got := b.String(); got != "0" {
		t.Errorf("zero String: got %q want %q", got, "0")
	}
	b.Value = 1234
	if got := b.String(); got != "1234" {
		t.Errorf("String: got %q want %q", got, "1234")
	}
}
