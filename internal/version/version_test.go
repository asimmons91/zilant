package version

import "testing"

func TestParseAndOrdering(t *testing.T) {
	valid := []string{"7.25", "7.25.0", " 7.25\n", "0", "6.58", "10.0.1"}
	for _, s := range valid {
		if _, err := Parse(s); err != nil {
			t.Fatalf("Parse(%q) unexpected error: %v", s, err)
		}
	}
	invalid := []string{"", "  ", "v7.25", "7.25-beta", "07.25", "7..25", "7.25.", ".7", "7.25+meta", "-1.2"}
	for _, s := range invalid {
		if _, err := Parse(s); err == nil {
			t.Fatalf("Parse(%q) expected error", s)
		}
	}
	a, _ := Parse("7.25")
	b, _ := Parse("7.25.0")
	if !a.Equal(b) {
		t.Fatal("7.25 should equal 7.25.0")
	}
	c, _ := Parse("7.25.1")
	if a.Compare(c) >= 0 {
		t.Fatal("7.25 should be less than 7.25.1")
	}
	d, _ := Parse("7.9")
	if a.Compare(d) <= 0 {
		t.Fatal("7.25 should be greater than 7.9")
	}
	e, _ := Parse("6.58")
	if e.Compare(a) >= 0 {
		t.Fatal("6.58 should be less than 7.25")
	}
}

func FuzzVersionParse(f *testing.F) {
	f.Add("7.25")
	f.Add("v7.25")
	f.Add("7.25-beta")
	f.Add("")
	f.Fuzz(func(t *testing.T, raw string) {
		v, err := Parse(raw)
		if err == nil {
			if len(v.Parts) == 0 {
				t.Fatalf("parsed version has no components: %q", raw)
			}
			again, err2 := Parse(v.String())
			if err2 != nil || again.Compare(v) != 0 {
				t.Fatalf("parse not round-trippable: %q", raw)
			}
		}
	})
}

func BenchmarkVersionParse(b *testing.B) {
	for i := 0; i < b.N; i++ {
		if _, err := Parse("7.25.1"); err != nil {
			b.Fatal(err)
		}
	}
}
