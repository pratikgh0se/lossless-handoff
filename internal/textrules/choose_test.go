package textrules

import "testing"

// The word cases of the 4.11 "Required test cases".
func TestChoose(t *testing.T) {
	critical := []string{"Save as critical", "Save as important", "Do not save"}
	both := []string{"All projects, critical", "All projects, important", "Only this project, critical", "Do not save"}
	for _, c := range []struct {
		words   string
		options []string
		want    string
	}{
		{"yes", critical, "Save as critical"},
		{"no, do not save that", critical, "Do not save"},
		{"show me the rule first", critical, ""},
		{"see the link I sent", critical, ""},
		{"check the token", critical, ""},
		{"yes, run 17 more iterations", critical, "Save as critical"},
		{"yes, but not now", critical, ""},
		{"is this really critical?", both, ""},
		{"Only this project, critical", both, "Only this project, critical"},
		{"All projects, important.", both, "All projects, important"},
	} {
		if got, _ := Choose(c.words, c.options, 1); got != c.want {
			t.Errorf("Choose(%q) = %q, want %q", c.words, got, c.want)
		}
	}
	if _, named := Choose("save 17", critical, 17); !named {
		t.Error("a number after a matched phrase names the entry")
	}
}
