package examples

import (
	"net/url"
	"strings"
	"testing"

	"github.com/baditaflorin/govideo2terminal/internal/resolve"
)

func TestNamesAreUniqueAndTypeable(t *testing.T) {
	seen := map[string]bool{}
	for _, e := range List() {
		if e.Name == "" || e.Name != strings.ToLower(e.Name) || strings.ContainsAny(e.Name, " /\\:") {
			t.Errorf("%q is not a name anyone can type", e.Name)
		}
		if seen[e.Name] {
			t.Errorf("name %q appears twice", e.Name)
		}
		seen[e.Name] = true
	}
}

func TestEveryExampleIsCompleteAndWellFormed(t *testing.T) {
	for _, e := range List() {
		u, err := url.Parse(e.Location)
		if err != nil || u.Scheme != "https" || u.Host == "" {
			t.Errorf("%s: %q is not an https URL", e.Name, e.Location)
		}
		if e.Title == "" || e.Size == "" || e.Credit == "" {
			t.Errorf("%s: title, size and credit are all required (the licence asks for credit)", e.Name)
		}
		if e.Start < 0 {
			t.Errorf("%s: negative start", e.Name)
		}
		if got := resolve.IsYouTube(e.Location); got != e.YouTube {
			t.Errorf("%s: YouTube flag is %v but the link says %v, so yt-dlp would be used wrongly", e.Name, e.YouTube, got)
		}
	}
}

func TestDemoNeedsNothingButFFmpeg(t *testing.T) {
	e, ok := Lookup("demo")
	if !ok {
		t.Fatal("there is no demo")
	}
	if e.YouTube {
		t.Error("the demo must not need yt-dlp: it is the first thing a new user runs")
	}
}

func TestLookupIgnoresCase(t *testing.T) {
	for _, name := range []string{"sintel", "SINTEL", "Sintel"} {
		if e, ok := Lookup(name); !ok || e.Name != "sintel" {
			t.Errorf("Lookup(%q) = %+v, %v", name, e, ok)
		}
	}
	for _, name := range []string{"", "nope", "sintel ", "movie.mp4"} {
		if _, ok := Lookup(name); ok {
			t.Errorf("Lookup(%q) found something", name)
		}
	}
}

func TestListReturnsACopy(t *testing.T) {
	l := List()
	l[0].Name = "changed"
	if List()[0].Name == "changed" {
		t.Error("List shares its storage with the catalog")
	}
}

func TestTableNamesEveryExampleAndHowToRunIt(t *testing.T) {
	table := Table()
	for _, e := range List() {
		if !strings.Contains(table, "govideo2terminal "+e.Name+"\n") {
			t.Errorf("the table does not show how to run %s", e.Name)
		}
	}
	for _, want := range []string{"CC BY 3.0", "yt-dlp", "-fullscreen"} {
		if !strings.Contains(table, want) {
			t.Errorf("the table does not mention %q", want)
		}
	}
}
