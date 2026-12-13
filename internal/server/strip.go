package server

import (
	"bytes"
	"encoding/json"
	"net/url"
	"strings"
)

const (
	// sourceQueryParam is the Elasticsearch query string parameter which carries the request body.
	sourceQueryParam = "source"
	// geoDistanceKey is the Elasticsearch sort key which contains the unit field we strip.
	geoDistanceKey = "_geo_distance"
	// unitKey is the field which is removed from geo distance sorts.
	unitKey = "unit"
)

// stripGeoDistanceUnit removes the "unit" field from any "_geo_distance" object
// found in the JSON encoded "source" query parameter.
//
// TEMPORARY: This works around an Elasticsearch bug triggered by the "unit" field.
// Remove once the upstream issue is resolved.
//
// The raw query is returned unchanged if the "source" param is missing, is not
// valid JSON, or contains no "unit" field to strip.
func stripGeoDistanceUnit(rawQuery string) string {
	if !strings.Contains(rawQuery, sourceQueryParam+"=") {
		return rawQuery
	}

	query, err := url.ParseQuery(rawQuery)
	if err != nil {
		return rawQuery
	}

	source := query.Get(sourceQueryParam)
	if source == "" {
		return rawQuery
	}

	decoder := json.NewDecoder(strings.NewReader(source))
	// Preserve numbers exactly as provided, rather than converting to float64.
	decoder.UseNumber()

	var body any
	if err := decoder.Decode(&body); err != nil {
		return rawQuery
	}

	if !removeGeoDistanceUnit(body) {
		return rawQuery
	}

	var buf bytes.Buffer

	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)

	if err := encoder.Encode(body); err != nil {
		return rawQuery
	}

	query.Set(sourceQueryParam, strings.TrimSuffix(buf.String(), "\n"))

	return query.Encode()
}

// removeGeoDistanceUnit walks the decoded JSON and deletes "unit" from every
// "_geo_distance" object. Returns true if anything was removed.
func removeGeoDistanceUnit(node any) bool {
	removed := false

	switch v := node.(type) {
	case map[string]any:
		for key, child := range v {
			if key == geoDistanceKey {
				if geo, ok := child.(map[string]any); ok {
					if _, exists := geo[unitKey]; exists {
						delete(geo, unitKey)

						removed = true
					}
				}
			}

			if removeGeoDistanceUnit(child) {
				removed = true
			}
		}
	case []any:
		for _, child := range v {
			if removeGeoDistanceUnit(child) {
				removed = true
			}
		}
	}

	return removed
}
