package server

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMascotListPreviewAndChoice(t *testing.T) {
	s, call := newTestServer(t)

	rec := call("GET", "/api/mascots", "")
	var list mascotListView
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || rec.Code != 200 {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	if len(list.Mascots) < 2 || list.Mascots[0].ID != "relay" || list.Selected != "relay" {
		t.Fatalf("the built-in mascot is first and chosen by default: %+v", list)
	}
	ids := map[string]bool{}
	for _, m := range list.Mascots {
		ids[m.ID] = true
	}
	if !ids["claude"] || !ids["linux"] || len(list.Mascots) != 3 {
		t.Errorf("the base mascots are written on the first start: %v", ids)
	}
	if !strings.HasSuffix(list.Dir, "mascots") {
		t.Errorf("the folder is reported: %q", list.Dir)
	}

	rec = call("GET", "/api/mascots/claude/preview", "")
	var pv mascotPreview
	if err := json.Unmarshal(rec.Body.Bytes(), &pv); err != nil || rec.Code != 200 || !strings.HasPrefix(pv.Image, "data:image/png;base64,") {
		t.Fatalf("a picture mascot previews as a PNG data URL: %d %.200s", rec.Code, rec.Body)
	}
	if rec = call("GET", "/api/mascots/..%2F..%2Fetc/preview", ""); rec.Code == 200 {
		t.Error("a path must not be accepted as a mascot name")
	}

	if rec = call("POST", "/api/settings", `{"mascot_name":"claude"}`); rec.Code != 200 {
		t.Fatalf("choose claude: %d %s", rec.Code, rec.Body)
	}
	if s.set.Get().MascotName != "claude" {
		t.Error("the choice is saved")
	}
	if rec = call("POST", "/api/settings", `{"mascot_name":"no-such-mascot"}`); rec.Code != 400 {
		t.Errorf("an unknown mascot is refused: %d", rec.Code)
	}
	if rec = call("POST", "/api/settings", `{"mascot_name":"relay"}`); rec.Code != 200 {
		t.Errorf("back to the built-in one: %d", rec.Code)
	}
}
