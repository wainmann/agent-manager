package update

import (
	"context"
	"errors"
	"regexp"
)

var nightlyTag = regexp.MustCompile(`^nightly-[0-9a-f]{8}$`)

func IsNightly(version string) bool { return nightlyTag.MatchString(version) }

func catalogHas(releases []Release, version string) bool {
	for _, release := range releases {
		if release.Version == version {
			return true
		}
	}
	return false
}

func nightlyResult(current string, releases []Release) Result {
	result := Result{}
	for _, release := range releases {
		if IsNightly(release.Version) {
			result.Releases = append(result.Releases, release)
		}
	}
	if len(result.Releases) == 0 {
		return result
	}
	newest := result.Releases[0]
	if newest.Version == current {
		return result
	}
	for _, release := range result.Releases {
		if release.Version == current && !newest.PublishedAt.After(release.PublishedAt) {
			return result
		}
	}
	result.Latest, result.URL = newest.Version, newest.URL
	return result
}

// RefreshChannel selects a channel for this invocation without storing a preference.
func RefreshChannel(ctx context.Context, configDir, current, channel string) (Result, error) {
	if channel != "nightly" && channel != "stable" {
		return Result{}, errors.New("update: channel must be nightly or stable")
	}
	return check(ctx, configDir, current, true, channel)
}
