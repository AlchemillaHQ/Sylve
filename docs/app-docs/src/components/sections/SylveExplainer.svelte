<script lang="ts">
  // Screenshots are the Zen interface from the web demo (public/landing/).
  const capabilities = [
    {
      id: "compute",
      label: "Compute",
      icon: "icon-[lucide--boxes]",
      title: "Run VMs, Jails and containers.",
      description:
        "Provision Bhyve VMs, FreeBSD and Linux Jails, and Podman containers. Snapshot, template, and migrate guests between hosts.",
      points: [
        "Cloud-Init and templates",
        "PCI passthrough and CPU pinning",
        "Containers from the Daemonless catalog",
        "Snapshots and migration",
      ],
      guide: "/guides/node/virtual-machines/creation/",
      alt: "Zen jail summary with live CPU and memory charts",
    },
    {
      id: "storage",
      label: "Storage",
      icon: "icon-[lucide--database]",
      title: "Build on ZFS.",
      description:
        "Create pools, filesystems, and zvols; schedule snapshots; replicate datasets to other hosts; and serve storage over Samba, NFS, or iSCSI.",
      points: ["Pools, datasets and zvols", "Periodic snapshots", "Replication and failover", "Samba, NFS and iSCSI"],
      guide: "/guides/node/storage/zfs/dashboard/",
      alt: "Zen ZFS dashboard with pool health, capacity and throughput",
    },
    {
      id: "network",
      label: "Network",
      icon: "icon-[lucide--network]",
      title: "Shape the network.",
      description:
        "Build bridges and virtual networks, enforce firewall and NAT policy, and run DHCP, mDNS, routing, or WireGuard on the host.",
      points: ["Bridges and interfaces", "Routes and network objects", "Firewall and NAT", "DHCP, mDNS and WireGuard"],
      guide: "/guides/node/network/firewall/traffic/",
      alt: "Zen firewall traffic rules with pass and block actions",
    },
    {
      id: "cluster",
      label: "Multi-node",
      icon: "icon-[lucide--server]",
      title: "Coordinate every host.",
      description:
        "Join FreeBSD hosts into a cluster, migrate guests, schedule replicated copies, fail over workloads, and restore from remote backups.",
      points: ["Encrypted node-to-node traffic", "Guest migration", "Replication policies", "Backup and restore"],
      guide: "/guides/data-center/cluster/",
      alt: "Zen cluster overview showing quorum, leader and member nodes",
    },
  ];

  let active = $state(0);
  let tabs: HTMLButtonElement[] = [];

  function onTabKeydown(event: KeyboardEvent) {
    const step = event.key === "ArrowRight" ? 1 : event.key === "ArrowLeft" ? -1 : 0;
    if (!step) return;
    event.preventDefault();
    active = (active + step + capabilities.length) % capabilities.length;
    tabs[active]?.focus();
  }
</script>

<section class="capabilities-section site-shell" id="capabilities">
  <div class="capabilities-header">
    <div>
      <p class="section-kicker">Sylve platform</p>
      <h2>Build and operate on FreeBSD.</h2>
    </div>
    <p>
      Run VMs, Jails and containers, manage ZFS storage and host networking,
      then coordinate workloads across a cluster.
    </p>
  </div>

  <div class="fact-strip" aria-label="Sylve platform facts">
    <div><strong>&lt;384 MB</strong><span>baseline memory</span></div>
    <div><strong>Bhyve, Jails, Podman</strong><span>workload runtimes</span></div>
    <div><strong>ZFS native</strong><span>storage and replication</span></div>
    <div><strong>BSD-2-Clause</strong><span>open source</span></div>
  </div>

  <div class="tour">
    <div class="tour-tabs" role="tablist" aria-label="Sylve capabilities">
      {#each capabilities as capability, index (capability.id)}
        <button
          bind:this={tabs[index]}
          type="button"
          role="tab"
          id={`tour-tab-${capability.id}`}
          aria-controls={`tour-panel-${capability.id}`}
          aria-selected={active === index}
          tabindex={active === index ? 0 : -1}
          onclick={() => (active = index)}
          onkeydown={onTabKeydown}
        >
          <span class={`${capability.icon} size-4`} aria-hidden="true"></span>
          {capability.label}
        </button>
      {/each}
    </div>

    <div class="tour-panels">
    {#each capabilities as capability, index (capability.id)}
      <div
        class="tour-panel"
        class:active={active === index}
        role="tabpanel"
        id={`tour-panel-${capability.id}`}
        aria-labelledby={`tour-tab-${capability.id}`}
        aria-hidden={active !== index}
        inert={active !== index}
      >
        <div class="tour-copy">
          <h3>{capability.title}</h3>
          <p>{capability.description}</p>
          <ul>
            {#each capability.points as point (point)}
              <li>
                <span class="icon-[lucide--check] size-4" aria-hidden="true"></span>
                {point}
              </li>
            {/each}
          </ul>
          <a class="tour-guide" href={capability.guide} data-astro-reload>
            Read the guide
            <span class="icon-[lucide--arrow-right] size-4" aria-hidden="true"></span>
          </a>
        </div>
        <figure class="tour-shot">
          <img
            class="shot-light"
            src={`/landing/zen-${capability.id}-light.webp`}
            alt={capability.alt}
            width="1560"
            height="630"
            loading="lazy"
            decoding="async"
          />
          <img
            class="shot-dark"
            src={`/landing/zen-${capability.id}-dark.webp`}
            alt={capability.alt}
            width="1560"
            height="630"
            loading="lazy"
            decoding="async"
          />
        </figure>
      </div>
    {/each}
    </div>
  </div>
</section>

<style>
  .tour {
    margin-top: 3rem;
  }

  .tour-tabs {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
  }

  .tour-tabs button {
    display: inline-flex;
    align-items: center;
    gap: 0.5rem;
    min-height: 2.4rem;
    padding: 0 1rem;
    border: 1px solid var(--border);
    border-radius: 999px;
    background: transparent;
    color: var(--muted-foreground);
    font: 500 0.9rem var(--sylve-font-sans);
    cursor: pointer;
    transition:
      background 160ms ease,
      color 160ms ease,
      border-color 160ms ease;
  }

  .tour-tabs button:hover {
    background: var(--accent);
    color: var(--foreground);
  }

  .tour-tabs button[aria-selected="true"] {
    border-color: transparent;
    background: var(--zen-highlight);
    color: var(--zen-highlight-foreground);
  }

  .tour-tabs button:focus-visible {
    outline: 2px solid var(--zen-accent);
    outline-offset: 2px;
  }

  .tour-panels {
    display: grid;
    margin-top: 2rem;
  }

  .tour-panel {
    display: grid;
    grid-area: 1 / 1;
    grid-template-columns: minmax(18rem, 1fr) minmax(0, 1.75fr);
    gap: 3rem;
    align-items: center;
    visibility: hidden;
    opacity: 0;
    transition: opacity 200ms ease, visibility 0s linear 200ms;
  }

  .tour-panel.active {
    visibility: visible;
    opacity: 1;
    transition: opacity 200ms ease;
  }

  /* Titles scale with the copy column so the longest stays on one line. */
  .tour-copy {
    container-type: inline-size;
  }

  .tour-copy h3 {
    margin: 0;
    font-size: clamp(1.1rem, 5.6cqi, 1.75rem);
    text-wrap: balance;
    font-weight: 650;
    line-height: 1.15;
    letter-spacing: -0.025em;
  }

  .tour-copy > p {
    margin: 0.9rem 0 0;
    color: var(--muted-foreground);
    font-size: 0.95rem;
    line-height: 1.65;
  }

  .tour-copy ul {
    display: grid;
    gap: 0.55rem;
    margin: 1.4rem 0 0;
    padding: 0;
    list-style: none;
  }

  .tour-copy li {
    display: flex;
    align-items: center;
    gap: 0.55rem;
    font-size: 0.9rem;
  }

  .tour-copy li span {
    color: var(--zen-accent);
  }

  .tour-guide {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    margin-top: 1.6rem;
    color: var(--zen-accent);
    font-size: 0.9rem;
    font-weight: 600;
    text-decoration: none;
  }

  .tour-guide:hover span {
    transform: translateX(2px);
  }

  .tour-guide span {
    transition: transform 160ms ease;
  }

  .tour-shot {
    margin: 0;
    overflow: hidden;
    border: 1px solid var(--border);
    border-radius: var(--sylve-radius);
    background: var(--card);
    box-shadow: 0 24px 60px -28px rgb(0 0 0 / 30%);
  }

  .tour-shot img {
    display: block;
    width: 100%;
    height: auto;
    -webkit-mask-image: linear-gradient(to bottom, #000 78%, transparent);
    mask-image: linear-gradient(to bottom, #000 78%, transparent);
  }

  .shot-dark {
    display: none !important;
  }

  :global(:root.dark) .shot-light {
    display: none !important;
  }

  :global(:root.dark) .shot-dark {
    display: block !important;
  }

  @media (max-width: 900px) {
    .tour-panel {
      grid-template-columns: 1fr;
      gap: 1.75rem;
    }
  }
</style>
