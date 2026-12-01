// Package examples is a short list of open-licence films that play well in a
// terminal, each with a name to type instead of a URL.
package examples

import (
	"fmt"
	"strings"
)

// Example is a film that can be played by name.
type Example struct {
	// Name is what the user types.
	Name string
	// Title says what it is.
	Title string
	// Location is the URL ffmpeg or yt-dlp opens.
	Location string
	// Size is a short description of what is fetched.
	Size string
	// Start is the position, in seconds, playback begins at.
	Start float64
	// Credit is the attribution the licence asks for.
	Credit string
	// YouTube is set for a link that needs yt-dlp.
	YouTube bool
}

const (
	sintel = "(c) copyright Blender Foundation | durian.blender.org, CC BY 3.0"
	bunny  = "(c) copyright 2008, Blender Foundation | bigbuckbunny.org, CC BY 3.0"
	steel  = "(CC) Blender Foundation | mango.blender.org, CC BY 3.0"
)

var catalog = []Example{
	{
		Name: "demo", Title: "Sintel, trailer",
		Location: "https://download.blender.org/durian/trailer/sintel_trailer-480p.mp4",
		Start:    14, // the trailer opens in fog and black; this is where Sintel appears
		Size:     "4 MB", Credit: sintel,
	},
	{
		Name: "sintel-trailer", Title: "Sintel, trailer",
		Location: "https://download.blender.org/durian/trailer/sintel_trailer-480p.mp4",
		Start:    14, // the trailer opens in fog and black; this is where Sintel appears
		Size:     "4 MB", Credit: sintel,
	},
	{
		Name: "tears-of-steel", Title: "Tears of Steel",
		Location: "https://download.blender.org/demo/movies/ToS/tears_of_steel_720p.mov",
		Start:    40, // past the titles, on a street in Amsterdam
		Size:     "streams a 372 MB file, fetching only what you watch", Credit: steel,
	},
	{
		Name: "big-buck-bunny", Title: "Big Buck Bunny",
		Location: "https://upload.wikimedia.org/wikipedia/commons/transcoded/c/c0/Big_Buck_Bunny_4K.webm/Big_Buck_Bunny_4K.webm.480p.vp9.webm",
		Start:    22, // the film opens on black; the forest starts here
		Size:     "480p from Wikimedia Commons", Credit: bunny,
	},
	{
		Name: "sintel", Title: "Sintel",
		Location: "https://upload.wikimedia.org/wikipedia/commons/transcoded/f/f1/Sintel_movie_4K.webm/Sintel_movie_4K.webm.480p.vp9.webm",
		Size:     "480p from Wikimedia Commons", Credit: sintel,
	},
	{
		Name: "big-buck-bunny-youtube", Title: "Big Buck Bunny",
		Location: "https://www.youtube.com/watch?v=YE7VzlLtp-4",
		Start:    22, // the film opens on black; the forest starts here
		Size:     "YouTube, quality can be changed while it plays", Credit: bunny, YouTube: true,
	},
	{
		Name: "sintel-youtube", Title: "Sintel",
		Location: "https://www.youtube.com/watch?v=eRsGyueVLvQ",
		Size:     "YouTube, quality can be changed while it plays", Credit: sintel, YouTube: true,
	},
}

// Lookup finds an example by name, ignoring case.
func Lookup(name string) (Example, bool) {
	for _, e := range catalog {
		if strings.EqualFold(e.Name, name) {
			return e, true
		}
	}
	return Example{}, false
}

// List returns every example, in the order they are shown.
func List() []Example { return append([]Example(nil), catalog...) }

// Table is the text printed by -examples: every name, what it is, and what it
// needs.
func Table() string {
	var b strings.Builder
	b.WriteString("Play any of these by name, with no URL to copy:\n\n")
	for _, e := range catalog {
		needs := "ffmpeg"
		if e.YouTube {
			needs = "ffmpeg and yt-dlp"
		}
		fmt.Fprintf(&b, "  govideo2terminal %s\n", e.Name)
		fmt.Fprintf(&b, "      %s. %s. Needs %s.\n", e.Title, e.Size, needs)
	}
	b.WriteString("\nThe films are the Blender Foundation's open movies, licensed CC BY 3.0:\n")
	b.WriteString("credit them if you reuse them. Add any flag, for example:\n\n")
	b.WriteString("  govideo2terminal -fullscreen tears-of-steel\n")
	b.WriteString("  govideo2terminal -mode ascii -scale 50 sintel-trailer\n")
	b.WriteString("  govideo2terminal -max-height 720 big-buck-bunny-youtube\n")
	return b.String()
}
