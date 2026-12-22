package dcc

import (
	"path/filepath"
	"testing"
)

func TestParseRejectsTraversal(t *testing.T) {
	for _, n := range []string{`../../evil.txt`, `/etc/evil`, `..`} {
		o, err := ParseDCCSend(`DCC SEND "` + n + `" 2130706433 5000 10`)
		if err == nil && (o.Filename != filepath.Base(o.Filename) || o.Filename == "..") {
			t.Errorf("%q accepted as Filename %q", n, o.Filename)
		}
	}
}

func TestParseDCCSend_KeepsNormalNames(t *testing.T) {
	for in, want := range map[string]string{
		`My Show S01E01.mkv`: `My Show S01E01.mkv`,
		`dir\file.bin`:       `file.bin`,
		`a/b/file.bin`:       `file.bin`,
		`.hidden`:            `.hidden`,
	} {
		o, err := ParseDCCSend(`DCC SEND "` + in + `" 2130706433 5000 10`)
		if err != nil || o.Filename != want {
			t.Errorf("%q: got %+v, %v; want %q", in, o, err, want)
		}
	}
}
