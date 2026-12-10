import type { TransitionConfig } from 'svelte/transition';

export function prefersReducedMotion(): boolean {
	if (typeof window === 'undefined' || !window.matchMedia) return false;
	return window.matchMedia('(prefers-reduced-motion: reduce)').matches;
}

/** Evaluador ligero de cubic-bezier(x1, y1, x2, y2) mediante búsqueda binaria en t. */
function cubicBezier(x1: number, y1: number, x2: number, y2: number): (x: number) => number {
	const sample = (a1: number, a2: number, t: number) =>
		((1 - 3 * a2 + 3 * a1) * t + (3 * a2 - 6 * a1)) * t * t + 3 * a1 * t;

	return (x: number): number => {
		if (x <= 0) return 0;
		if (x >= 1) return 1;
		let lo = 0;
		let hi = 1;
		for (let i = 0; i < 12; i++) {
			const mid = (lo + hi) * 0.5;
			if (sample(x1, x2, mid) < x) lo = mid;
			else hi = mid;
		}
		return sample(y1, y2, (lo + hi) * 0.5);
	};
}

const easeDrawer = cubicBezier(0.32, 0.72, 0, 1);
const easeOut = cubicBezier(0.23, 1, 0.32, 1);

export function drawerSlide(
	_node: Element,
	params: { duration?: number } = {}
): TransitionConfig {
	if (prefersReducedMotion()) {
		return {
			duration: 150,
			easing: easeOut,
			css: (t) => `opacity: ${t};`
		};
	}
	return {
		duration: params.duration ?? 240,
		easing: easeDrawer,
		css: (t) => `transform: translateX(${(1 - t) * 100}%);`
	};
}

export function backdropFade(
	_node: Element,
	params: { duration?: number } = {}
): TransitionConfig {
	return {
		duration: prefersReducedMotion() ? 150 : (params.duration ?? 180),
		easing: easeOut,
		css: (t) => `opacity: ${t};`
	};
}

export function pillFloat(
	_node: Element,
	params: { duration?: number } = {}
): TransitionConfig {
	if (prefersReducedMotion()) {
		return {
			duration: 150,
			easing: easeOut,
			css: (t) => `opacity: ${t};`
		};
	}
	return {
		duration: params.duration ?? 160,
		easing: easeOut,
		css: (t) => `opacity: ${t}; transform: translateY(${(1 - t) * 6}px);`
	};
}
