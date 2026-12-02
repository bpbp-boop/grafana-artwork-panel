// Package data embeds reviewed taxonomy and provider contract fixtures in the backend binary.
package data

import "embed"

// Files is the immutable application data set.
//
//go:embed taxonomy/*.json provider-fixtures/*/*.json packs/*.json.gz
var Files embed.FS
