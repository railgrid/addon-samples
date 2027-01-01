import React from 'react';
import { AbsoluteFill, interpolate, spring, useCurrentFrame, useVideoConfig } from '../railframe';

export interface BlankStarterProps extends Record<string, unknown> {
  title: string;
  subtitle: string;
  accentColor: string;
}

export const blankStarterDefaultProps: BlankStarterProps = {
  title: 'Untitled Composition',
  subtitle: 'Edit src/compositions/BlankStarter.tsx to craft your video.',
  accentColor: '#3b82f6',
};

export const BlankStarter: React.FC<BlankStarterProps> = ({ title, subtitle, accentColor }) => {
  const frame = useCurrentFrame();
  const { fps } = useVideoConfig();
  const reveal = spring({ frame, fps, config: { damping: 14, stiffness: 140 } });

  return (
    <AbsoluteFill
      style={{
        alignItems: 'center',
        justifyContent: 'center',
        background: `radial-gradient(circle at 50% 35%, ${accentColor}26 0%, #09090b 70%)`,
        padding: 64,
      }}
    >
      <div
        style={{
          textAlign: 'center',
          opacity: reveal,
          transform: `translateY(${interpolate(reveal, [0, 1], [24, 0])}px)`,
        }}
      >
        <h1 style={{ margin: 0, fontSize: 64, fontWeight: 800, color: '#fafafa' }}>{title}</h1>
        <p style={{ marginTop: 18, fontSize: 26, color: '#a1a1aa' }}>{subtitle}</p>
      </div>
    </AbsoluteFill>
  );
};
