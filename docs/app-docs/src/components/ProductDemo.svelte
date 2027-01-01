<script lang="ts">
  import { onMount } from "svelte";
  import Throbber from "../../../../web/src/lib/components/custom/Throbber.svelte";

  // The demo root redirects to the interface's home page (Zen by default).
  // In dev the demo runs on port 6173 (see scripts/dev.mjs) of whichever host
  // serves the docs, so it is resolved in the browser; `localhost` would break
  // for remote browsers. The deployed docs serve the demo themselves, starting
  // at Zen's home page (see worker.js).
  let demoUrl = $state<string>(
    import.meta.env.PUBLIC_SYLVE_DEMO_URL ||
      (import.meta.env.DEV ? "" : "/leto/summary"),
  );

  const designWidth = 1440;
  const designHeight = 860;
  // The throbber stands in until the demo reports ready; this caps the wait
  // if an older demo build never sends the message.
  const readyFallbackMs = 8000;
  // The demo boots in its own theme; give it time to apply ours before showing it.
  const themeSettleMs = 250;

  let container: HTMLDivElement;
  let demoFrame: HTMLIFrameElement;
  let loaded = $state(false);
  let scale = $state(1);
  let revealTimer: number | undefined;

  const currentTheme = (): "light" | "dark" =>
    document.documentElement.classList.contains("dark") ? "dark" : "light";

  const syncDemoTheme = () => {
    demoFrame?.contentWindow?.postMessage(
      { type: "sylve-demo-theme", theme: currentTheme() },
      new URL(demoUrl, window.location.href).origin,
    );
  };

  const revealDemo = () => {
    window.clearTimeout(revealTimer);
    loaded = true;
  };

  const handleDemoReady = (event: MessageEvent) => {
    if (
      event.source === demoFrame?.contentWindow &&
      event.data?.type === "sylve-demo-ready"
    ) {
      syncDemoTheme();
      window.clearTimeout(revealTimer);
      revealTimer = window.setTimeout(revealDemo, themeSettleMs);
    }
  };

  onMount(() => {
    if (!demoUrl) {
      demoUrl = `${window.location.protocol}//${window.location.hostname}:6173/`;
    }

    const observer = new ResizeObserver(([entry]) => {
      scale = Math.min(1, entry.contentRect.width / designWidth);
    });

    const themeObserver = new MutationObserver(syncDemoTheme);

    observer.observe(container);
    themeObserver.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ["class", "data-theme"],
    });
    window.addEventListener("message", handleDemoReady);

    return () => {
      window.clearTimeout(revealTimer);
      observer.disconnect();
      themeObserver.disconnect();
      window.removeEventListener("message", handleDemoReady);
    };
  });
</script>

<section class="demo-section" aria-label="Interactive Sylve demo">
  <div class="demo-frame">
    <header class="demo-meta">
      <div>
        <span class="demo-status" aria-hidden="true"></span>
        <span>Live demo</span>
      </div>
      <div class="demo-meta-context">
        <span>3 nodes</span>
        <span class="demo-note">Sample data</span>
        <a
          class="demo-launch"
          href={demoUrl || undefined}
          target="_blank"
          rel="noopener noreferrer"
        >
          Open full
          <span class="icon-[lucide--arrow-up-right]" aria-hidden="true"></span>
        </a>
      </div>
    </header>

    <div
      class="demo-container"
      bind:this={container}
      style={`--demo-scale:${scale}`}
    >
      <div class="demo-loading" class:hidden={loaded} role="status" aria-label="Loading Sylve demo">
        <Throbber showText={false} />
      </div>
      {#if demoUrl}
      <iframe
        bind:this={demoFrame}
        src={demoUrl}
        title="Sylve web interface demo"
        width={designWidth}
        height={designHeight}
        class:loaded
        onload={() => {
          syncDemoTheme();
          window.clearTimeout(revealTimer);
          revealTimer = window.setTimeout(revealDemo, readyFallbackMs);
        }}
        allow="fullscreen"
        sandbox="allow-scripts allow-same-origin allow-forms allow-modals allow-downloads allow-pointer-lock"
        referrerpolicy="no-referrer"
      ></iframe>
      {/if}
    </div>
  </div>
</section>

<style>
  .demo-section {
    display: grid;
  }

  .demo-launch {
    display: inline-flex;
    flex: none;
    align-items: center;
    justify-content: center;
    gap: 0.4rem;
    min-height: 1.85rem;
    padding: 0 0.65rem;
    border-radius: 0.4rem;
    background: var(--primary);
    color: var(--primary-foreground);
    font-size: 0.72rem;
    font-weight: 600;
    text-decoration: none;
    transition:
      background 160ms ease,
      transform 160ms ease;
  }

  .demo-launch:hover {
    background: color-mix(in oklab, var(--primary) 88%, var(--background));
    transform: translateY(-1px);
  }

  .demo-launch span {
    width: 0.75rem;
    height: 0.75rem;
  }

  .demo-frame {
    overflow: hidden;
    border: 1px solid var(--border);
    border-radius: var(--sylve-radius);
    background: var(--card);
    box-shadow: 0 24px 60px -24px rgb(0 0 0 / 28%);
  }

  .demo-meta {
    display: flex;
    min-height: 2.8rem;
    align-items: center;
    justify-content: space-between;
    gap: 1rem;
    padding: 0 0.9rem;
    border-bottom: 1px solid var(--border);
    background: var(--card);
    color: var(--foreground);
    font-size: 0.78rem;
    font-weight: 500;
  }

  .demo-meta > div {
    display: flex;
    align-items: center;
    gap: 0.5rem;
  }

  .demo-status {
    width: 0.42rem;
    height: 0.42rem;
    flex: none;
    border-radius: 999px;
    background: #4ade80;
    box-shadow: 0 0 0 3px rgb(74 222 128 / 10%);
  }

  .demo-meta-context {
    color: var(--muted-foreground);
    font-weight: 400;
  }

  .demo-note {
    color: var(--muted-foreground);
  }

  .demo-note::before {
    content: "·";
    margin-right: 0.5rem;
  }

  .demo-container {
    position: relative;
    /* Sized in CSS so the frame is right from the first paint; the iframe
       inside is scaled to fit by JS and stays hidden until the demo is ready. */
    aspect-ratio: 1440 / 860;
    min-height: 0;
    overflow: hidden;
    background: var(--card);
  }

  iframe {
    position: absolute;
    inset: 0 auto auto 0;
    display: block;
    width: 1440px;
    height: 860px;
    border: 0;
    opacity: 0;
    transform: scale(var(--demo-scale));
    transform-origin: top left;
    transition: opacity 450ms ease;
  }

  iframe.loaded {
    opacity: 1;
  }

  .demo-loading {
    position: absolute;
    inset: 0;
    z-index: 1;
    display: grid;
    place-items: center;
    background: var(--card);
    --throbber-primary: var(--foreground);
    transition: opacity 450ms ease;
  }

  .demo-loading.hidden {
    opacity: 0;
    visibility: hidden;
    transition:
      opacity 450ms ease,
      visibility 0s linear 450ms;
  }

  :global(.demo-loading .throbber-root) {
    height: auto;
  }

  :global(.demo-loading #thrb) {
    width: clamp(3rem, 7vw, 5rem);
    height: auto;
  }

  @media (max-width: 40rem) {
    .demo-meta {
      min-height: 2.6rem;
      padding-inline: 0.7rem;
      font-size: 0.66rem;
    }

    .demo-note {
      display: none;
    }

    .demo-frame {
      border-radius: 0.5rem;
    }
  }

</style>
