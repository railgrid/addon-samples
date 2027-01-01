import React, { useContext, useEffect } from 'react';
import {
  SequenceFrameContext,
  SequenceMetaContext,
  SequenceRegistryContext,
  useCurrentFrame,
} from './context';

export interface AbsoluteFillProps extends React.HTMLAttributes<HTMLDivElement> {
  children?: React.ReactNode;
}

export const AbsoluteFill: React.FC<AbsoluteFillProps> = ({ style, children, ...rest }) => {
  return (
    <div
      {...rest}
      style={{
        position: 'absolute',
        top: 0,
        left: 0,
        right: 0,
        bottom: 0,
        width: '100%',
        height: '100%',
        display: 'flex',
        flexDirection: 'column',
        ...style,
      }}
    >
      {children}
    </div>
  );
};

export interface SequenceProps {
  from?: number;
  durationInFrames?: number;
  premountFor?: number;
  postmountFor?: number;
  name?: string;
  layout?: 'absolute-fill' | 'none';
  style?: React.CSSProperties;
  children?: React.ReactNode;
}

export const Sequence: React.FC<SequenceProps> = ({
  from = 0,
  durationInFrames = Infinity,
  premountFor = 0,
  postmountFor = 0,
  name,
  layout = 'absolute-fill',
  style,
  children,
}) => {
  const parentFrame = useCurrentFrame();
  const parentMeta = useContext(SequenceMetaContext);
  const seqRegistry = useContext(SequenceRegistryContext);
  const globalFrom = parentMeta.from + from;
  const finiteDuration = Number.isFinite(durationInFrames) ? durationInFrames : undefined;

  useEffect(() => {
    if (!seqRegistry) return;
    const label = name || '';
    if (!label) return;
    return seqRegistry.registerSequence({
      name: label,
      from: globalFrom,
      durationInFrames: finiteDuration,
    });
  }, [seqRegistry, name, globalFrom, finiteDuration]);

  const activeStart = from;
  const activeEnd = from + durationInFrames;
  const mountStart = activeStart - Math.max(0, premountFor);
  const mountEnd = activeEnd + Math.max(0, postmountFor);

  if (parentFrame < mountStart || parentFrame >= mountEnd) {
    return null;
  }

  const isPremountedOrPostmounted = parentFrame < activeStart || parentFrame >= activeEnd;
  const localFrame = Math.max(0, parentFrame - from);

  const hiddenStyle: React.CSSProperties | undefined = isPremountedOrPostmounted
    ? { visibility: 'hidden', pointerEvents: 'none' }
    : undefined;

  const content =
    layout === 'none' ? (
      isPremountedOrPostmounted ? (
        <div style={hiddenStyle}>{children}</div>
      ) : (
        <>{children}</>
      )
    ) : (
      <AbsoluteFill data-sequence-name={name} style={{ ...style, ...hiddenStyle }}>
        {children}
      </AbsoluteFill>
    );

  return (
    <SequenceMetaContext.Provider value={{ from: globalFrom, durationInFrames: finiteDuration }}>
      <SequenceFrameContext.Provider value={localFrame}>{content}</SequenceFrameContext.Provider>
    </SequenceMetaContext.Provider>
  );
};

export interface SeriesSequenceProps {
  durationInFrames: number;
  offset?: number;
  premountFor?: number;
  postmountFor?: number;
  name?: string;
  layout?: 'absolute-fill' | 'none';
  style?: React.CSSProperties;
  children?: React.ReactNode;
}

const SeriesSequence: React.FC<SeriesSequenceProps> = ({ children }) => <>{children}</>;

export interface SeriesProps {
  children?: React.ReactNode;
}

export const Series: React.FC<SeriesProps> & {
  Sequence: React.FC<SeriesSequenceProps>;
} = ({ children }) => {
  const items = React.Children.toArray(children).filter(React.isValidElement);
  let cursor = 0;
  return (
    <>
      {items.map((child, idx) => {
        const props = child.props as SeriesSequenceProps;
        const offset = props.offset ?? 0;
        const start = cursor + offset;
        const duration = props.durationInFrames ?? 0;
        cursor = start + duration;
        return (
          <Sequence
            key={child.key ?? idx}
            from={start}
            durationInFrames={duration}
            premountFor={props.premountFor}
            postmountFor={props.postmountFor}
            name={props.name}
            layout={props.layout}
            style={props.style}
          >
            {props.children}
          </Sequence>
        );
      })}
    </>
  );
};

Series.Sequence = SeriesSequence;
