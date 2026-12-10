import { useEffect, useRef } from 'react';
import { prefersReducedMotion } from '../motion';
import type { CubeField, FieldMode } from './cubeField';

interface Props {
  mode: FieldMode;
  /** Increment to make the cubes pulse outwards. */
  burst?: number;
  opacity?: number;
  count?: number;
}

/**
 * Full-bleed three.js cube field behind a screen. three.js is loaded lazily so
 * it never blocks first paint; nothing renders if WebGL is unavailable.
 */
export function CubeBackground({ mode, burst = 0, opacity = 1, count }: Props) {
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const fieldRef = useRef<CubeField | null>(null);
  const modeRef = useRef(mode);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return undefined;
    let cancelled = false;
    const onMove = (e: PointerEvent) =>
      fieldRef.current?.setPointer((e.clientX / window.innerWidth) * 2 - 1, (e.clientY / window.innerHeight) * 2 - 1);
    void import('./cubeField').then(({ CubeField: Field }) => {
      if (cancelled) return;
      try {
        const accent = getComputedStyle(document.documentElement).getPropertyValue('--acc').trim() || '#C6FF3D';
        const field = new Field(canvas, { accent, count, calm: prefersReducedMotion() });
        field.setMode(modeRef.current);
        fieldRef.current = field;
        window.addEventListener('pointermove', onMove);
      } catch {
        // No WebGL: the CSS grid behind it still looks fine.
      }
    });
    return () => {
      cancelled = true;
      window.removeEventListener('pointermove', onMove);
      fieldRef.current?.dispose();
      fieldRef.current = null;
    };
  }, [count]);

  useEffect(() => {
    modeRef.current = mode;
    fieldRef.current?.setMode(mode);
  }, [mode]);

  useEffect(() => {
    if (burst > 0) fieldRef.current?.burst(1);
  }, [burst]);

  return <canvas ref={canvasRef} className="cube-bg" style={{ opacity }} aria-hidden="true" />;
}
