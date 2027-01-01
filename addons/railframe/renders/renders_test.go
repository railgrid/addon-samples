/*
Copyright 2026 The Railgrid Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package renders

import (
	"bytes"
	"context"
	"testing"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
	"github.com/railgrid/addon-samples/addons/railframe/migrations"
)

func TestCreateListGetDelete(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ws := db.Workspace("ws-alpha")
	otherWS := db.Workspace("ws-beta")
	ctx := context.Background()

	jpegStub := []byte{0xff, 0xd8, 0xff, 0xd9}
	created, err := Create(ctx, ws, Render{
		VideoProjectUID: "uid-1",
		VideoProject:    "launch-demo",
		CompositionID:   "RailgridDemo",
		Mode:            "storyboard",
		FPS:             30,
		Width:           1920,
		Height:          1080,
		DurationFrames:  180,
		PropsJSON:       `{"headline":"Hello"}`,
		CreatedBy:       "alice",
	}, []KeyframeInput{
		{Frame: 0, MediaType: "image/jpeg", Data: jpegStub},
		{Frame: 90, MediaType: "image/jpeg", Data: jpegStub},
	})
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}
	if len(created.Keyframes) != 2 {
		t.Fatalf("expected 2 keyframes, got %d", len(created.Keyframes))
	}

	// Workspace isolation
	otherList, err := List(ctx, otherWS, "", 10)
	if err != nil {
		t.Fatalf("list other ws: %v", err)
	}
	if len(otherList) != 0 {
		t.Fatalf("expected 0 renders in other workspace, got %d", len(otherList))
	}

	list, err := List(ctx, ws, "launch-demo", 10)
	if err != nil {
		t.Fatalf("list ws: %v", err)
	}
	if len(list) != 1 || len(list[0].Keyframes) != 2 {
		t.Fatalf("unexpected list result: %+v", list)
	}

	mt, data, found, err := GetKeyframe(ctx, ws, created.Keyframes[0].ID)
	if err != nil || !found || mt != "image/jpeg" || !bytes.Equal(data, jpegStub) {
		t.Fatalf("unexpected keyframe: mt=%s found=%v err=%v", mt, found, err)
	}

	deleted, err := Delete(ctx, ws, created.ID)
	if err != nil || !deleted {
		t.Fatalf("delete failed: deleted=%v err=%v", deleted, err)
	}

	_, _, foundAfter, err := GetKeyframe(ctx, ws, created.Keyframes[0].ID)
	if err != nil || foundAfter {
		t.Fatalf("expected cascaded delete of keyframe, found=%v err=%v", foundAfter, err)
	}
}
