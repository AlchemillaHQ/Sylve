<script lang="ts">
  // Answers are trusted static HTML so they can link to the guides.
  const docLink = (href: string, label: string) => `<a href="${href}" data-astro-reload>${label}</a>`;

  const faq = [
    {
      question: "Is Sylve free?",
      answer: `Yes. Sylve is open source under the BSD-2-Clause license, with no proprietary core or artificial restrictions. If it is useful to you, consider <a href="https://github.com/sponsors/AlchemillaHQ" target="_blank" rel="noopener noreferrer">sponsoring the project</a>.`,
      value: "free",
    },
    {
      question: "Do I need to know FreeBSD?",
      answer:
        "Not for day-to-day work. The ISO installs FreeBSD and Sylve together, and the web interface covers VMs, Jails, containers, storage, and networking. FreeBSD knowledge helps when you troubleshoot or install Sylve on a host you already run.",
      value: "freebsd-knowledge",
    },
    {
      question: "What do I need to run it?",
      answer: `FreeBSD 15 or later and, for VMs and Jails, a ZFS pool. The ISO installer sets up both on amd64 machines; on arm64 or an existing FreeBSD host, install with <code>pkg install sylve</code> instead. Sylve itself uses less than 384 MB of memory and one vCPU. See ${docLink("/getting-started/", "Getting Started")}.`,
      value: "requirements",
    },
    {
      question: "Can I try it in a VM or on a cloud server?",
      answer:
        "Yes. The ISO installs in a VM as well as on bare metal. Running Bhyve guests inside it needs nested virtualization, which many VPS providers, including Hetzner, do not offer. Jails, containers, and everything else still work.",
      value: "try-it",
    },
    {
      question: "What can I run on it?",
      answer:
        "FreeBSD, Linux, and Windows VMs on Bhyve, including Windows 11 with a virtual TPM; FreeBSD and Linux Jails; and Podman containers from FreeBSD or Linux images, including apps from the Daemonless catalog.",
      value: "workloads",
    },
    {
      question: "Can I bring my existing VMs?",
      answer: `Yes, by converting and importing their disks. The ${docLink("/guides/one-shot-guides/import-vmware-vm/", "VMware import guide")} walks through converting a VMDK and creating a VM from it.`,
      value: "import",
    },
    {
      question: "How is Sylve different from Proxmox?",
      answer: `Proxmox is built on Linux with KVM and LXC. Sylve is built on FreeBSD with Bhyve, Jails, Podman, and ZFS, and has its own clustering, replication, and backups. ${docLink("/docs/#why-sylve-why-not-proxmox-truenas-cockpit-or-others", "See the full comparison")}, including TrueNAS and Cockpit.`,
      value: "proxmox-comparison",
    },
    {
      question: "Can I cluster hosts and fail over?",
      answer:
        "Yes. Sylve joins hosts into a built-in cluster over encrypted, authenticated node-to-node traffic. You can migrate VMs and Jails between nodes, schedule replicated copies, and fail a workload over to another host.",
      value: "cluster",
    },
    {
      question: "How do updates work?",
      answer: `ISO installs update Sylve from the web interface under System → Updates, which verifies each release and restarts Sylve after you approve. The same page updates the FreeBSD base system and packages. Installs from <code>pkg</code> update through <code>pkg</code>. See ${docLink("/guides/node/settings/system/updates/", "Updates")}.`,
      value: "updates",
    },
    {
      question: "Can I automate it?",
      answer: `Yes. Sylve has a REST API, documented in the ${docLink("/api-reference/", "API reference")}, and a <code>sylve</code> command-line tool for VMs, Jails, containers, and networking (see the ${docLink("/guides/node/cli-console/getting-started/", "CLI guide")}). AI agents work really well with Sylve: point yours at the <a href="/openapi.json" target="_blank" rel="noopener">OpenAPI spec</a> to get started.`,
      value: "automation",
    },
  ];

  let openItem = $state<string | null>(faq[0]?.value ?? null);

  function toggle(item: string) {
    openItem = openItem === item ? null : item;
  }
</script>

<section class="faq-section site-shell" aria-labelledby="faq-title">
  <div class="faq-intro">
    <p class="section-kicker">Common questions</p>
    <h2 id="faq-title">Know what fits before you install.</h2>
    <p>
      Still deciding if Sylve fits your environment? Read the
      <a href="/docs/" data-astro-reload>documentation</a> or talk with us on
      <a href="https://discord.gg/bJB826JvXK">Discord</a>.
    </p>
  </div>

  <div class="faq-list">
    {#each faq as item, index (item.value)}
      <div class="faq-item" class:open={openItem === item.value}>
        <button onclick={() => toggle(item.value)} aria-expanded={openItem === item.value}>
          <small>{String(index + 1).padStart(2, "0")}</small>
          <span>{item.question}</span>
          <i class:open={openItem === item.value} aria-hidden="true"></i>
        </button>
        {#if openItem === item.value}
          <p>{@html item.answer}</p>
        {/if}
      </div>
    {/each}
  </div>
</section>

<style>
  .faq-list { overflow: hidden; border: 1px solid color-mix(in oklab, var(--foreground) 12%, transparent); border-radius: var(--sylve-radius); background: color-mix(in oklab, var(--foreground) 2%, transparent); }
  .faq-item { border-bottom: 1px solid color-mix(in oklab, var(--foreground) 13%, transparent); }
  .faq-item:last-child { border-bottom: 0; }
  .faq-item.open { background: color-mix(in oklab, var(--foreground) 2.5%, transparent); }
  .faq-item button { display: grid; grid-template-columns: 2.2rem 1fr auto; align-items: center; gap: .8rem; width: 100%; padding: 1.25rem 1.3rem; border: 0; background: transparent; color: var(--foreground); text-align: left; cursor: pointer; }
  .faq-item small { color: var(--muted-foreground); font: .7rem var(--sylve-font-sans); }
  .faq-item span { font-size: 1rem; font-weight: 520; letter-spacing: -.015em; }
  .faq-item i { position: relative; width: 1.75rem; height: 1.75rem; border: 1px solid color-mix(in oklab, var(--foreground) 13%, transparent); border-radius: 50%; }
  .faq-item i::before, .faq-item i::after { content: ""; position: absolute; left: 25%; top: 50%; width: 50%; height: 1px; background: currentColor; transition: transform 180ms ease; }
  .faq-item i::after { transform: rotate(90deg); }
  .faq-item i.open::after { transform: rotate(0); }
  .faq-item p :global(a) { color: var(--zen-accent); text-decoration: underline; text-decoration-color: color-mix(in oklab, currentColor 40%, transparent); text-underline-offset: .2em; }
  .faq-item p :global(a:hover) { text-decoration-color: currentColor; }
  .faq-item p :global(code) { padding: .1rem .3rem; border: 1px solid var(--border); border-radius: .3rem; color: var(--foreground); font: .82rem var(--sylve-font-mono); }
  .faq-item p { max-width: 44rem; margin: -.2rem 4.4rem 0 4.3rem; padding-bottom: 1.35rem; color: var(--muted-foreground); font-size: .88rem; line-height: 1.7; }
  @media (max-width: 560px) {
    .faq-item button { grid-template-columns: 1.6rem 1fr auto; padding-inline: 1rem; }
    .faq-item p { margin: -.1rem 1rem 0; padding-bottom: 1.25rem; }
  }
</style>
