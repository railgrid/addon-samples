import React from 'react';
import { AbsoluteFill, loadGoogleFont } from '../railframe';

const archivo = loadGoogleFont('Archivo', { weights: ['600', '700', '800'] });
const mono = loadGoogleFont('IBM Plex Mono', { weights: ['400', '600'] });

export interface StyleframeCardProps extends Record<string, unknown> {
  eyebrow: string;
  headline: string;
  subheadline: string;
  accentColor: string;
  darkTheme: boolean;
}

export const styleframeCardDefaultProps: StyleframeCardProps = {
  eyebrow: 'RAILFRAME STILL · 16:9',
  headline: 'One open platform for teams and agents.',
  subheadline: 'Deterministic React/TSX frames, Google Fonts, OffthreadVideo, and WebCodecs MP4 export.',
  accentColor: '#6b48e8',
  darkTheme: false,
};

export const StyleframeCard: React.FC<StyleframeCardProps> = ({
  eyebrow,
  headline,
  subheadline,
  accentColor,
  darkTheme,
}) => {
  const bg = darkTheme ? '#05040B' : '#F6F5FC';
  const fg = darkTheme ? '#E9E9F2' : '#14152A';
  const muted = darkTheme ? '#8A8CA6' : '#565975';
  const border = darkTheme ? 'rgba(255,255,255,0.12)' : '#E4E2F0';

  return (
    <AbsoluteFill
      style={{
        background: `radial-gradient(ellipse 75% 65% at 50% 45%, ${accentColor}26 0%, ${bg} 70%)`,
        justifyContent: 'center',
        alignItems: 'center',
        padding: '0 110px',
        textAlign: 'center',
        fontFamily: `${archivo.fontFamily}, system-ui, sans-serif`,
      }}
    >
      <div
        style={{
          fontFamily: `${mono.fontFamily}, ui-monospace, monospace`,
          fontSize: 15,
          fontWeight: 600,
          letterSpacing: '0.2em',
          color: accentColor,
          padding: '8px 18px',
          borderRadius: 999,
          border: `1px solid ${border}`,
          background: darkTheme ? 'rgba(17,19,32,0.75)' : 'rgba(255,255,255,0.85)',
          marginBottom: 28,
        }}
      >
        {eyebrow}
      </div>
      <h1
        style={{
          margin: 0,
          fontSize: 76,
          lineHeight: 1.04,
          fontWeight: 800,
          letterSpacing: '-0.04em',
          color: fg,
          maxWidth: 980,
        }}
      >
        {headline}
      </h1>
      <p
        style={{
          margin: '24px 0 0',
          fontSize: 26,
          lineHeight: 1.4,
          color: muted,
          maxWidth: 820,
        }}
      >
        {subheadline}
      </p>
    </AbsoluteFill>
  );
};
