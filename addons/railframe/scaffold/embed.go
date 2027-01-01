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

// Package scaffold embeds the clean-room React/TSX Railframe video studio
// project template seeded into apps.ai.railgrid.ai simple-webapp Projects.
package scaffold

import (
	"embed"
	"io/fs"
	"strings"
)

//go:embed all:files
var filesFS embed.FS

// File is one UTF-8 file in the Railframe starter project.
type File struct {
	Path    string
	Content string
}

// Files returns every starter file for the given seed template
// ("marketing-demo" or "blank").
func Files(seedTemplate string) ([]File, error) {
	var out []File
	err := fs.WalkDir(filesFS, "files", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel := strings.TrimPrefix(path, "files/")
		raw, err := fs.ReadFile(filesFS, path)
		if err != nil {
			return err
		}
		content := string(raw)
		if rel == "src/Root.tsx" && seedTemplate == "blank" {
			content = blankRootTSX
		}
		out = append(out, File{Path: rel, Content: content})
		return nil
	})
	return out, err
}

const blankRootTSX = `import React from 'react';
import { Composition, RailframeRoot } from './railframe';
import { BlankStarter, blankStarterDefaultProps } from './compositions/BlankStarter';
import { RailgridDemo, railgridDemoDefaultProps } from './compositions/RailgridDemo';

export const Root: React.FC = () => {
  return (
    <RailframeRoot>
      <Composition
        id="blank-starter"
        title="Blank Starter"
        component={BlankStarter}
        durationInFrames={150}
        fps={30}
        width={1280}
        height={720}
        defaultProps={blankStarterDefaultProps}
      />
      <Composition
        id="railgrid-demo"
        title="Railgrid Product Launch"
        component={RailgridDemo}
        durationInFrames={180}
        fps={30}
        width={1280}
        height={720}
        defaultProps={railgridDemoDefaultProps}
      />
    </RailframeRoot>
  );
};
`
