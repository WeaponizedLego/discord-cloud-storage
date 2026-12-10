import { animate, stagger } from 'animejs';

export function prefersReducedMotion(): boolean {
  return typeof window.matchMedia === 'function' && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
}

/** Cascades elements in: the signature entrance used on every screen change. */
export function staggerIn(targets: Element[] | NodeListOf<Element>, options: { y?: number; x?: number; step?: number } = {}): void {
  const list = Array.from(targets);
  if (list.length === 0 || prefersReducedMotion()) return;
  const { y = 26, x = 0, step = 40 } = options;
  animate(list, {
    opacity: [0, 1],
    translateY: [y, 0],
    translateX: [x, 0],
    duration: 900,
    ease: 'outExpo',
    delay: stagger(step),
  });
}

/** Sweeps the thin route bar across the top of the page. */
export function sweepRouteBar(bar: HTMLElement | null): void {
  if (!bar || prefersReducedMotion()) return;
  animate(bar, {
    width: ['0%', '100%'],
    opacity: [1, 0],
    duration: 900,
    ease: 'inOutQuart',
  });
}
