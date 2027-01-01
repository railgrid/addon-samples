import React from 'react';
import {
  AbsoluteFill,
  Easing,
  Sequence,
  Series,
  interpolate,
  interpolateColors,
  loadGoogleFont,
  measureSpring,
  spring,
  useCurrentFrame,
  useVideoConfig,
} from '../railframe';

const archivo = loadGoogleFont('Archivo', { weights: ['600', '700', '800'] });
const mono = loadGoogleFont('IBM Plex Mono', { weights: ['400', '600'] });

export interface RailgridDemoProps extends Record<string, unknown> {
  brandName: string;
  headline: string;
  subheadline: string;
  accentColor: string;
  showGrid: boolean;
  gridOpacity: number;
}

export const railgridDemoDefaultProps: RailgridDemoProps = {
  brandName: 'RAILFRAME',
  headline: 'Deterministic Video in React & TSX',
  subheadline: 'Code-first motion graphics with Google Fonts, OffthreadVideo, and WebCodecs MP4 export.',
  accentColor: '#6b48e8',
  showGrid: true,
  gridOpacity: 0.06,
};

const EXPO_OUT = Easing.bezier(0.16, 1, 0.3, 1);

const IntroScene: React.FC<RailgridDemoProps> = ({ brandName, headline, accentColor }) => {
  const frame = useCurrentFrame();
  const { fps } = useVideoConfig();

  const badgeSpring = spring({ frame, fps, config: { damping: 14, stiffness: 160 } });
  const titleSpring = spring({ frame, fps, delay: 8, config: { damping: 16, stiffness: 130 } });
  const settleFrame = measureSpring({ fps, config: { damping: 16, stiffness: 130 } });
  const lineW = interpolate(frame, [12, Math.max(42, settleFrame)], [0, 360], {
    extrapolateLeft: 'clamp',
    extrapolateRight: 'clamp',
    easing: EXPO_OUT,
  });

  return (
    <AbsoluteFill
      style={{
        alignItems: 'center',
        justifyContent: 'center',
        padding: 80,
      }}
    >
      <div
        style={{
          opacity: badgeSpring,
          transform: `translateY(${interpolate(badgeSpring, [0, 1], [18, 0])}px)`,
          padding: '8px 18px',
          borderRadius: 999,
          border: `1px solid ${accentColor}66`,
          background: `${accentColor}22`,
          color: '#c4b5fd',
          fontFamily: `${mono.fontFamily}, ui-monospace, monospace`,
          fontSize: 15,
          fontWeight: 600,
          letterSpacing: 3.5,
          marginBottom: 28,
        }}
      >
        {brandName}
      </div>

      <h1
        style={{
          margin: 0,
          maxWidth: 980,
          textAlign: 'center',
          fontFamily: `${archivo.fontFamily}, system-ui, sans-serif`,
          fontSize: 74,
          lineHeight: 1.04,
          fontWeight: 800,
          letterSpacing: -2.5,
          color: '#fafafa',
          opacity: titleSpring,
          transform: `translateY(${interpolate(titleSpring, [0, 1], [36, 0])}px)`,
        }}
      >
        {headline}
      </h1>

      <div
        style={{
          marginTop: 32,
          height: 4,
          width: lineW,
          borderRadius: 4,
          background: `linear-gradient(90deg, ${accentColor}, #2fd6a0)`,
        }}
      />
    </AbsoluteFill>
  );
};

const MetricsScene: React.FC<RailgridDemoProps> = ({ subheadline, accentColor }) => {
  const frame = useCurrentFrame();
  const { fps } = useVideoConfig();

  const headerOpacity = interpolate(frame, [0, 16], [0, 1], {
    extrapolateLeft: 'clamp',
    extrapolateRight: 'clamp',
  });

  const metrics = [
    { label: 'Frame Accuracy', value: '100%' },
    { label: 'Export Codec', value: 'H.264 MP4' },
    { label: 'Deterministic', value: 'Video + Stills' },
  ];

  return (
    <AbsoluteFill
      style={{
        alignItems: 'center',
        justifyContent: 'center',
        padding: 80,
        gap: 44,
      }}
    >
      <p
        style={{
          margin: 0,
          maxWidth: 820,
          textAlign: 'center',
          fontFamily: `${archivo.fontFamily}, system-ui, sans-serif`,
          fontSize: 32,
          lineHeight: 1.35,
          fontWeight: 600,
          color: '#e4e4e7',
          opacity: headerOpacity,
          transform: `translateY(${interpolate(headerOpacity, [0, 1], [16, 0])}px)`,
        }}
      >
        {subheadline}
      </p>

      <div style={{ display: 'flex', gap: 28, width: '100%', maxWidth: 980 }}>
        {metrics.map((item, idx) => {
          const cardProgress = spring({
            frame,
            fps,
            delay: 8 + idx * 7,
            config: { damping: 15, stiffness: 150 },
          });
          return (
            <div
              key={item.label}
              style={{
                flex: 1,
                padding: '32px 28px',
                borderRadius: 14,
                background: 'rgba(17, 19, 32, 0.88)',
                border: '1px solid rgba(255, 255, 255, 0.12)',
                boxShadow: `0 20px 40px -15px ${accentColor}44`,
                opacity: cardProgress,
                transform: `translateY(${interpolate(cardProgress, [0, 1], [28, 0])}px) scale(${interpolate(cardProgress, [0, 1], [0.94, 1])})`,
              }}
            >
              <div
                style={{
                  fontFamily: `${mono.fontFamily}, ui-monospace, monospace`,
                  fontSize: 13,
                  textTransform: 'uppercase',
                  letterSpacing: 1.6,
                  color: '#a1a1aa',
                  marginBottom: 12,
                }}
              >
                {item.label}
              </div>
              <div
                style={{
                  fontFamily: `${archivo.fontFamily}, system-ui, sans-serif`,
                  fontSize: 36,
                  fontWeight: 800,
                  color: '#ffffff',
                }}
              >
                {item.value}
              </div>
            </div>
          );
        })}
      </div>
    </AbsoluteFill>
  );
};

const OutroScene: React.FC<RailgridDemoProps> = ({ brandName, accentColor }) => {
  const frame = useCurrentFrame();
  const { fps } = useVideoConfig();
  const pop = spring({ frame, fps, config: { damping: 12, stiffness: 170 } });
  const glow = interpolate(frame, [0, 48], [0.28, 0.72], {
    extrapolateLeft: 'clamp',
    extrapolateRight: 'clamp',
  });
  const borderColor = interpolateColors(frame, [0, 45], [accentColor, '#2fd6a0']);

  return (
    <AbsoluteFill
      style={{
        alignItems: 'center',
        justifyContent: 'center',
      }}
    >
      <div
        style={{
          padding: '32px 58px',
          borderRadius: 18,
          border: `1.5px solid ${borderColor}`,
          background: 'rgba(15, 23, 42, 0.92)',
          boxShadow: `0 0 90px ${accentColor}${Math.round(glow * 255)
            .toString(16)
            .padStart(2, '0')}`,
          transform: `scale(${interpolate(pop, [0, 1], [0.85, 1])})`,
          opacity: pop,
          textAlign: 'center',
        }}
      >
        <div
          style={{
            fontFamily: `${archivo.fontFamily}, system-ui, sans-serif`,
            fontSize: 48,
            fontWeight: 800,
            letterSpacing: 2,
            color: '#ffffff',
          }}
        >
          {brandName}
        </div>
        <div
          style={{
            marginTop: 10,
            fontFamily: `${mono.fontFamily}, ui-monospace, monospace`,
            fontSize: 16,
            color: '#c4b5fd',
          }}
        >
          Ready to Render · 1280×720 @ 30fps
        </div>
      </div>
    </AbsoluteFill>
  );
};

export const RailgridDemo: React.FC<RailgridDemoProps> = (props) => {
  const frame = useCurrentFrame();
  const { durationInFrames } = useVideoConfig();

  const bgShift = interpolate(frame, [0, durationInFrames], [0, 38]);
  const bgTone = interpolateColors(frame, [0, 100, durationInFrames - 1], ['#090813', '#0e0c21', '#070a14']);
  const progressPct = interpolate(frame, [0, durationInFrames - 1], [0, 100], {
    extrapolateLeft: 'clamp',
    extrapolateRight: 'clamp',
  });

  return (
    <AbsoluteFill
      style={{
        background: `radial-gradient(circle at ${28 + bgShift}% 25%, ${props.accentColor}38 0%, ${bgTone} 65%)`,
      }}
    >
      {props.showGrid && (
        <Sequence from={0} durationInFrames={durationInFrames} name="Grid">
          <div
            style={{
              position: 'absolute',
              inset: 0,
              backgroundImage: `linear-gradient(rgba(255,255,255,${props.gridOpacity}) 1px, transparent 1px), linear-gradient(90deg, rgba(255,255,255,${props.gridOpacity}) 1px, transparent 1px)`,
              backgroundSize: '48px 48px',
            }}
          />
        </Sequence>
      )}

      <Series>
        <Series.Sequence durationInFrames={65} name="Intro">
          <IntroScene {...props} />
        </Series.Sequence>
        <Series.Sequence durationInFrames={65} name="Metrics">
          <MetricsScene {...props} />
        </Series.Sequence>
        <Series.Sequence durationInFrames={50} name="Outro">
          <OutroScene {...props} />
        </Series.Sequence>
      </Series>

      <div
        style={{
          position: 'absolute',
          left: 48,
          right: 48,
          bottom: 28,
          height: 4,
          borderRadius: 999,
          background: 'rgba(255, 255, 255, 0.14)',
          overflow: 'hidden',
        }}
      >
        <div
          style={{
            height: '100%',
            width: `${progressPct}%`,
            background: `linear-gradient(90deg, ${props.accentColor}, #2fd6a0)`,
          }}
        />
      </div>
    </AbsoluteFill>
  );
};
