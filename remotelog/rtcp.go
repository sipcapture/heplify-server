package remotelog

import (
	"encoding/json"
	"errors"
)

var errRTCPNotObject = errors.New("payload is not a JSON object")

// rtcpWithCID decodes an RTCP JSON report, adds the call id under "cid" and
// encodes it again. A payload that is valid JSON but not an object (null, a
// number, an array, a string) is rejected with an error, so the caller falls
// back to writing the raw payload. Unmarshalling "null" into a map leaves it
// nil, and writing to a nil map panics.
func rtcpWithCID(payload, cid string) ([]byte, error) {
	var document map[string]any
	if err := json.Unmarshal([]byte(payload), &document); err != nil {
		return nil, err
	}
	if document == nil {
		return nil, errRTCPNotObject
	}
	document["cid"] = cid
	return json.Marshal(document)
}
