// Captures for the node Summary page (src/content/docs/guides/node/). Run with:
//   npm run capture -- guides/node
// See "Capturing screenshots and videos" in the docs contribution guide.

// Commander charts are ECharts canvases: CPU, RAM, then network. Their range
// slider runs along the bottom; the handles start at the ends of the strip.
const SLIDER = { y: 0.875, left: 0.042, right: 0.993 };

async function commanderChart(page, index) {
    const canvases = await page.$$('canvas');
    const box = await canvases[index].boundingBox();
    const at = (x, y) => ({ x: box.x + box.width * x, y: box.y + box.height * y });
    return { box, at };
}

const zenChart = (panel) => `::-p-xpath(//section[.//h2[normalize-space()="${panel}"]]//div[@role="img"])`;
const zenPanel = (panel) => `::-p-xpath(//section[.//h2[normalize-space()="${panel}"]])`;

/** @type {import('../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'node-summary-tour',
            dir: 'summary-assets',
            type: 'video',
            path: '/{node}/summary',
            async run({ page, mode, pointer, sleep }) {
                await sleep(800);
                if (mode === 'commander') {
                    const cpu = await commanderChart(page, 0);
                    await pointer.moveTo(cpu.at(0.5, 0.4), { duration: 700 });
                    await pointer.drag(cpu.at(SLIDER.left, SLIDER.y), cpu.at(0.55, SLIDER.y), { duration: 1400 });
                    await sleep(600);
                    await pointer.moveTo(cpu.at(0.8, 0.4), { duration: 900 });
                    await sleep(900);
                    return;
                }

                await pointer.moveTo(zenChart('CPU'), { at: { x: 0.05, y: 0.5 }, duration: 700 });
                await pointer.moveTo(zenChart('CPU'), { at: { x: 0.95, y: 0.5 }, duration: 1600 });
                await pointer.moveTo(zenChart('Network'), { at: { x: 0.1, y: 0.5 }, duration: 900 });
                await pointer.moveTo(zenChart('Network'), { at: { x: 0.9, y: 0.5 }, duration: 1400 });
                await pointer.moveTo(zenPanel('Storage Pools'), { at: { x: 0.5, y: 0.75 }, duration: 800 });
                await sleep(500);
                await pointer.moveTo(zenPanel('Workloads'), { at: { x: 0.5, y: 0.5 }, duration: 800 });
                await sleep(800);
            },
        },
        {
            name: 'node-summary-chart-controls',
            dir: 'summary-assets',
            type: 'video',
            path: '/{node}/summary',
            async prepare({ page, mode, sleep }) {
                if (mode !== 'commander') return;
                // Start with the CPU and RAM charts in view, like the original clip.
                await page.evaluate(() => document.querySelector('.h-full.w-full.overflow-y-auto')?.scrollBy(0, 420));
                await sleep(600);
            },
            async run({ page, mode, pointer, sleep }) {
                await sleep(700);
                if (mode === 'commander') {
                    const cpu = await commanderChart(page, 0);
                    await pointer.drag(cpu.at(SLIDER.left, SLIDER.y), cpu.at(0.45, SLIDER.y), { duration: 1200 });
                    await sleep(300);
                    // Move the selected band by dragging its middle.
                    await pointer.drag(cpu.at(0.72, SLIDER.y), cpu.at(0.6, SLIDER.y), { duration: 1000 });
                    await sleep(300);
                    await pointer.moveTo(cpu.at(0.3, 0.45), { duration: 700 });
                    await pointer.moveTo(cpu.at(0.7, 0.45), { duration: 1400 });
                    await sleep(900);
                    return;
                }

                await pointer.click('::-p-xpath(//button[contains(normalize-space(), "Last 15 minutes")])', { duration: 800 });
                await sleep(500);
                await pointer.click('::-p-xpath(//*[@role="menuitemradio"][contains(normalize-space(), "Last 24 hours")])', {
                    duration: 600,
                });
                await sleep(1200);
                await pointer.moveTo(zenChart('CPU'), { at: { x: 0.1, y: 0.5 }, duration: 800 });
                await pointer.moveTo(zenChart('CPU'), { at: { x: 0.9, y: 0.5 }, duration: 1800 });
                await sleep(900);
            },
        },
    ],
};
