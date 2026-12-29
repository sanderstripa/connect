package main

import "encoding/json"

func chromePreferencesContainsConnect(raw []byte) bool {
	var p struct {
		Extensions struct {
			Settings map[string]json.RawMessage `json:"settings"`
		} `json:"extensions"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return false
	}
	entry, ok := p.Extensions.Settings["gmhibjohmhkchkongeibochdfidjiiic"]
	if !ok {
		return false
	}
	var obj map[string]json.RawMessage
	return json.Unmarshal(entry, &obj) == nil && len(obj) > 0
}
