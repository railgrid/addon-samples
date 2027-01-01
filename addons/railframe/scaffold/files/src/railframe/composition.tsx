import React from 'react';
import { createRoot } from 'react-dom/client';
import type { VideoConfig } from './context';

export interface CompositionProps<TProps extends Record<string, unknown> = Record<string, unknown>> {
  id: string;
  title?: string;
  component: React.ComponentType<TProps>;
  fps: number;
  width: number;
  height: number;
  durationInFrames: number;
  defaultProps?: TProps;
}

export interface StillProps<TProps extends Record<string, unknown> = Record<string, unknown>> {
  id: string;
  title?: string;
  component: React.ComponentType<TProps>;
  width: number;
  height: number;
  defaultProps?: TProps;
}

export interface FolderProps {
  name: string;
  children?: React.ReactNode;
}

export interface RegisteredComposition extends VideoConfig {
  component: React.ComponentType<Record<string, unknown>>;
}

export const Composition: React.FC<CompositionProps<any>> = () => null;
Composition.displayName = 'RailframeComposition';

export const Still: React.FC<StillProps<any>> = () => null;
Still.displayName = 'RailframeStill';

export const Folder: React.FC<FolderProps> = ({ children }) => <>{children}</>;
Folder.displayName = 'RailframeFolder';

/**
 * Ergonomic root registration helper for registerRoot(Root).
 */
export function registerRoot(RootComponent: React.ComponentType): void {
  if (typeof document === 'undefined') return;
  const container = document.getElementById('root');
  if (!container) {
    throw new Error('Railframe registerRoot could not find #root element');
  }
  createRoot(container).render(
    <React.StrictMode>
      <RootComponent />
    </React.StrictMode>,
  );
}
