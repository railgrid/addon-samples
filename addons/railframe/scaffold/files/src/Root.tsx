import React from 'react';
import { Composition, Folder, RailframeRoot, Still } from './railframe';
import { RailgridDemo, railgridDemoDefaultProps } from './compositions/RailgridDemo';
import { BlankStarter, blankStarterDefaultProps } from './compositions/BlankStarter';
import { StyleframeCard, styleframeCardDefaultProps } from './compositions/StyleframeCard';

export const Root: React.FC = () => {
  return (
    <RailframeRoot>
      <Folder name="Marketing">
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
      </Folder>
      <Folder name="Templates">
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
      </Folder>
      <Folder name="Stills">
        <Still
          id="cover-card"
          title="Launch Cover Card"
          component={StyleframeCard}
          width={1920}
          height={1080}
          defaultProps={styleframeCardDefaultProps}
        />
      </Folder>
    </RailframeRoot>
  );
};
