package localcache

import (
	"errors"
	"fmt"
	"strings"
	"time"

	pbd "github.com/brotherlogic/discogs/proto"
	pb "github.com/brotherlogic/gramophile/proto"
	"google.golang.org/protobuf/proto"
)

const (
	// FileMagic is the 4-byte magic prefix identifying a unified local cache file.
	FileMagic = "GRMC"
	// FormatVersion is the 1-byte wire format version immediately following FileMagic.
	FormatVersion byte = 1
	// SchemaVersion is the expected protobuf LocalCache schema_version value.
	SchemaVersion uint32 = 1
	// DefaultTTL is the default cache entry and full-sync time-to-live duration.
	DefaultTTL = 7 * 24 * time.Hour

	headerSize = len(FileMagic) + 1
)

// ErrCorruptOrLegacy is returned when raw cache bytes are truncated, malformed,
// use an unrecognized magic/version/schema, contain unknown fields, or match a legacy format.
var ErrCorruptOrLegacy = errors.New("corrupt or legacy local cache format")

// Encode serializes cache behind the 5-byte magic/version header ("GRMC\x01").
// It stamps SchemaVersion without mutating the caller's message and safely handles nil input.
func Encode(cache *pb.LocalCache) ([]byte, error) {
	var toMarshal *pb.LocalCache
	if cache == nil {
		toMarshal = &pb.LocalCache{SchemaVersion: SchemaVersion}
	} else {
		toMarshal = proto.Clone(cache).(*pb.LocalCache)
		toMarshal.SchemaVersion = SchemaVersion
	}

	payload, err := proto.Marshal(toMarshal)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal local cache: %w", err)
	}

	out := make([]byte, headerSize+len(payload))
	copy(out, FileMagic)
	out[len(FileMagic)] = FormatVersion
	copy(out[headerSize:], payload)
	return out, nil
}

// Decode validates the 5-byte header ("GRMC\x01") and unmarshals a pb.LocalCache payload.
// Corrupt, truncated, legacy, mismatched-version, or unknown-field payloads return ErrCorruptOrLegacy.
func Decode(raw []byte) (*pb.LocalCache, error) {
	if len(raw) < headerSize {
		return nil, ErrCorruptOrLegacy
	}
	if string(raw[:len(FileMagic)]) != FileMagic || raw[len(FileMagic)] != FormatVersion {
		return nil, ErrCorruptOrLegacy
	}

	cache := &pb.LocalCache{}
	if err := proto.Unmarshal(raw[headerSize:], cache); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCorruptOrLegacy, err)
	}
	if cache.GetSchemaVersion() != SchemaVersion {
		return nil, ErrCorruptOrLegacy
	}
	if len(cache.ProtoReflect().GetUnknown()) > 0 {
		return nil, ErrCorruptOrLegacy
	}

	if cache.Instances == nil {
		cache.Instances = make(map[int64]*pb.CachedInstance)
	}
	if cache.Releases == nil {
		cache.Releases = make(map[int64]*pb.CachedRelease)
	}

	return cache, nil
}

// ExtractArtist joins non-empty artist names from rel with ", ".
// Returns "" if rel is nil or has no non-empty artist names.
func ExtractArtist(rel *pbd.Release) string {
	if rel == nil {
		return ""
	}
	var names []string
	for _, a := range rel.GetArtists() {
		if name := a.GetName(); name != "" {
			names = append(names, name)
		}
	}
	return strings.Join(names, ", ")
}

// ExtractTitle returns the title of rel, or "" if rel is nil.
func ExtractTitle(rel *pbd.Release) string {
	if rel == nil {
		return ""
	}
	return rel.GetTitle()
}

// FormatCLIArtistTitle formats artist and title for CLI display.
// If both artist and title are empty and displayFallback is non-empty, displayFallback is returned.
// Otherwise an empty artist is rendered as "NO_ARTIST" and formatted as "<artist> - <title>".
func FormatCLIArtistTitle(artist, title, displayFallback string) string {
	if artist == "" && title == "" && displayFallback != "" {
		return displayFallback
	}
	displayArtist := artist
	if displayArtist == "" {
		displayArtist = "NO_ARTIST"
	}
	return fmt.Sprintf("%s - %s", displayArtist, title)
}
