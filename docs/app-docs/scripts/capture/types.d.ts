// Types for page capture scripts in captures/. Reference them with:
//   /** @type {import('<relative path>/scripts/capture/types').CaptureScript} */
import type { BoundingBox, Page } from 'puppeteer-core';

export type Mode = 'commander' | 'zen';

type Target = string | { x: number; y: number };
type Fraction = { x: number; y: number };

export interface Pointer {
    readonly position: { x: number; y: number };
    /** Glide to a selector, element, or point. `at` is a point inside the element as fractions of its box. */
    moveTo(target: Target, options?: { at?: Fraction; duration?: number }): Promise<{ x: number; y: number }>;
    hover(target: Target, options?: { at?: Fraction; duration?: number }): Promise<{ x: number; y: number }>;
    click(target: Target, options?: { at?: Fraction; duration?: number }): Promise<void>;
    drag(from: Target, to: Target, options?: { at?: Fraction; toAt?: Fraction; duration?: number }): Promise<void>;
}

export interface CaptureContext {
    page: Page;
    mode: Mode;
    /** Hostname of the node the session signed in to; also substituted for `{node}` in paths. */
    node: string;
    pointer: Pointer;
    /** Navigate within the app (paths may contain `{node}`) and wait for it to settle. */
    goto(path: string, options?: { waitFor?: string; delay?: number }): Promise<void>;
    settle(options?: { waitFor?: string; delay?: number }): Promise<void>;
    sleep(ms: number): Promise<void>;
}

export interface Shot {
    /** Output name. Commander files use it as is; Zen files add `-zen`. */
    name: string;
    /** Output folder relative to the docs page's folder. Defaults to the page's folder. */
    dir?: string;
    /** `screenshot` (default) saves WebP; `video` saves MP4. */
    type?: 'screenshot' | 'video';
    /** Modes to capture. Defaults to both. */
    modes?: Mode[];
    /** App path to open first, e.g. `/{node}/summary`. */
    path: string | ((context: { mode: Mode; node: string }) => string);
    /** Selector to wait for after navigating, optionally per mode. */
    waitFor?: string | Partial<Record<Mode, string>>;
    /** Extra settle time after navigating, in milliseconds. Defaults to 1500. */
    delay?: number;
    /** Runs before capturing; not recorded in videos. */
    prepare?(context: CaptureContext): Promise<void>;
    /** Screenshot: final interactions before the capture. Video: the recorded walkthrough. */
    run?(context: CaptureContext): Promise<void>;
    /** Screenshot only: capture this region instead of the full viewport. */
    clip?: BoundingBox;
    /** Screenshot only: capture just this element, plus `clipPadding` pixels around it (default 24). */
    clipTo?: string;
    clipPadding?: number;
}

export interface CaptureScript {
    shots: Shot[];
}
