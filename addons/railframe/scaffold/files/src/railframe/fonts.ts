import { continueRender, delayRender } from './context';

export interface GoogleFontOptions {
  weights?: string[];
  subsets?: string[];
  display?: 'auto' | 'block' | 'swap' | 'fallback' | 'optional';
}

export interface LoadedGoogleFont {
  fontFamily: string;
  waitUntilDone: () => Promise<void>;
}

const loadedLinks = new Map<string, Promise<void>>();

/**
 * Google Fonts helper: injects a deduplicated
 * Google Fonts CSS2 <link>, holds delayRender() until the requested weights
 * finish loading in document.fonts, and returns the CSS fontFamily name.
 */
export function loadGoogleFont(
  family: string,
  options: GoogleFontOptions = {},
): LoadedGoogleFont {
  const weights = options.weights?.length ? options.weights : ['400', '600', '700'];
  const display = options.display ?? 'swap';
  const encodedFamily = encodeURIComponent(family).replace(/%20/g, '+');
  const sortedWeights = Array.from(new Set(weights))
    .map((w) => w.trim())
    .filter(Boolean)
    .sort()
    .join(';');
  const href = `https://fonts.googleapis.com/css2?family=${encodedFamily}:wght@${sortedWeights}&display=${display}`;

  const waitUntilDone = (): Promise<void> => {
    if (typeof document === 'undefined') return Promise.resolve();
    const existing = loadedLinks.get(href);
    if (existing) return existing;

    const handle = delayRender(`Font:${family}`);
    const promise = new Promise<void>((resolve) => {
      let done = false;
      let timer: ReturnType<typeof setTimeout> | undefined;
      const settle = () => {
        if (done) return;
        done = true;
        if (timer !== undefined) clearTimeout(timer);
        continueRender(handle);
        resolve();
      };
      // Guard against unreachable font CDNs stalling headless frame capture.
      timer = setTimeout(settle, 3000);

      const link = document.createElement('link');
      link.rel = 'stylesheet';
      link.href = href;
      link.setAttribute('data-railframe-font', family);

      const finish = async () => {
        try {
          if (document.fonts) {
            await Promise.allSettled(
              weights.map((w) => document.fonts.load(`${w} 16px "${family}"`)),
            );
            await document.fonts.ready;
          }
        } catch {
          // Ignore font load errors in offline/sandboxed renderers.
        } finally {
          settle();
        }
      };

      link.onload = () => {
        void finish();
      };
      link.onerror = () => {
        settle();
      };
      document.head.appendChild(link);
    });

    loadedLinks.set(href, promise);
    return promise;
  };

  void waitUntilDone();

  return {
    fontFamily: `"${family}"`,
    waitUntilDone,
  };
}
