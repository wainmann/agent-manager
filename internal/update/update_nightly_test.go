package update

import (
	"slices"
	"testing"
	"time"
)

func TestNightlyBetweenPublicationBounds(t *testing.T) {
	now := time.Now()
	releases := []Release{
		{Version: "nightly-1234abcd", PublishedAt: now.Add(time.Hour)},
		{Version: "v1.0.0", PublishedAt: now},
		{Version: "nightly-ffffffff", PublishedAt: now.Add(-time.Hour)},
		{Version: "nightly-abcdef01", PublishedAt: now},
	}
	for _, test := range []struct {
		after, through string
		want           []string
		complete       bool
	}{
		{"nightly-ffffffff", "nightly-abcdef01", []string{"nightly-abcdef01"}, true},
		{"nightly-00000000", "nightly-abcdef01", []string{"nightly-ffffffff", "nightly-abcdef01"}, false},
		{"nightly-abcdef01", "nightly-abcdef01", nil, true},
		{"nightly-1234abcd", "nightly-abcdef01", nil, false},
		{"nightly-ffffffff", "nightly-00000000", nil, false},
		{"", "nightly-abcdef01", nil, false},
		{"nightly-ffffffff", "v1.0.0", nil, false},
	} {
		got := NightlyBetween(releases, test.after, test.through)
		var versions []string
		for _, release := range got.Releases {
			versions = append(versions, release.Version)
		}
		if !slices.Equal(versions, test.want) || got.Complete != test.complete {
			t.Fatalf("%s through %s = %+v, want %v complete=%v", test.after, test.through, got, test.want, test.complete)
		}
	}
	if releases[0].Version != "nightly-1234abcd" {
		t.Fatal("range sorting changed the catalog")
	}
}
