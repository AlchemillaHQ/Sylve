<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { getBasicInfoResult } from '$lib/api/info/basic';
	import { getJailRootMountPoint } from '$lib/api/jail/jail';
	import {
		modifyAdditionalOptions,
		modifyDevFSRules,
		modifyFstab,
		modifyResolvConf
	} from '$lib/api/jail/options';
	import { getBasicSettings } from '$lib/api/system/settings';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import Panel from '$lib/components/zen/Dashboard/Panel.svelte';
	import { allowed, hostDetail, nodePath } from '$lib/stores/permissions.svelte';
	import { ExecPhaseDefs } from '$lib/types/jail/jail';
	import { asResult, isAPIResponse } from '$lib/utils/http';
	import { generateSimpleLinuxFSTab } from '$lib/utils/jail/jail';
	import { onDestroy, onMount } from 'svelte';
	import EditButton from '../../../VMs/VM/EditButton.svelte';
	import Fact from '../../../VMs/VM/Fact.svelte';
	import { ALLOWED_OPTIONS, DNS_PRESETS } from '../../Create/create';
	import { editBlock } from '../../jails';
	import { getJailPage } from '../context';
	import Allowed from './Allowed.svelte';
	import Hooks from './Hooks.svelte';
	import Metadata from './Metadata.svelte';
	import { lines } from './options';
	import Startup from './Startup.svelte';
	import Text from './Text.svelte';

	type Editing =
		| 'startup'
		| 'dns'
		| 'allowed'
		| 'fstab'
		| 'additional'
		| 'devfs'
		| 'metadata'
		| 'hooks';

	const SHOWN = 4;
	const page = getJailPage();
	const { hostname, ctId } = page;
	const path = `/jail/${ctId}`;
	const lifetime = new AbortController();
	const canOptions = allowed('Guest.Config.Options', path);
	const hostAdmin = allowed('Sys.Modify', nodePath(hostname));
	const LABELS = new Map(ALLOWED_OPTIONS.map((option) => [option.value, option.label]));

	let devfsOff = $state(false);
	let wolService = $state<boolean | null>(null);
	let root = $state<string | null>(null);
	let editing = $state<Editing | null>(null);

	let jail = $derived(page.jail);
	let live = $derived(page.live ?? undefined);
	let blocks = $derived({
		options: editBlock(live, canOptions),
		host: hostAdmin ? editBlock(live, true) : 'Only host administrators can change these'
	});
	let hooks = $derived(
		ExecPhaseDefs.filter((phase) =>
			(jail?.jailHooks ?? []).some(
				(hook) => hook.phase === phase.key && hook.enabled && hook.script?.trim()
			)
		)
	);

	async function load() {
		const options = { hostname, signal: lifetime.signal };
		const [basic, settings, mount] = await Promise.all([
			asResult(getBasicInfoResult(options)),
			hostDetail(hostname, () => asResult(getBasicSettings(hostname)), null),
			asResult(getJailRootMountPoint(ctId, options))
		]);
		if (lifetime.signal.aborted) return;
		if (basic && !isAPIResponse(basic)) devfsOff = basic.devFSDisabled;
		if (settings && !isAPIResponse(settings)) {
			wolService = settings.services.includes('wol-server');
		}
		if (mount && !isAPIResponse(mount)) root = mount.mountPoint || null;
	}

	void load().catch(() => undefined);
	onMount(() => page.onRefresh(load));
	onDestroy(() => lifetime.abort());

	function saved() {
		void page.refresh();
	}

	function count(value: number, one: string, many: string): string {
		return `${value} ${value === 1 ? one : many}`;
	}
</script>

{#snippet preview(text: string | null | undefined, empty: string)}
	{@const entries = lines(text)}
	{#if entries.length === 0}
		<p class="text-muted-foreground text-sm">{empty}</p>
	{:else}
		<ul class="grid min-w-0 gap-0.5">
			{#each entries.slice(0, SHOWN) as line, index (index)}
				<li class="truncate font-mono text-xs leading-5" title={line}>{line}</li>
			{/each}
			{#if entries.length > SHOWN}
				<li class="text-muted-foreground text-xs leading-5">{entries.length - SHOWN} more</li>
			{/if}
		</ul>
	{/if}
{/snippet}

{#snippet dnsTools(set: (next: string) => void)}
	<DropdownMenu.Root>
		<DropdownMenu.Trigger>
			{#snippet child({ props })}
				<Button {...props} variant="outline" size="sm" class="h-7 gap-1.5 text-xs">
					<span class="icon-[lucide--wand-sparkles] size-3.5" aria-hidden="true"></span>
					Fill In
				</Button>
			{/snippet}
		</DropdownMenu.Trigger>
		<DropdownMenu.Content align="end" class="z-60 w-52">
			{#each Object.entries(DNS_PRESETS) as [key, preset] (key)}
				<DropdownMenu.Item class="cursor-pointer" onSelect={() => set(preset.text)}>
					{preset.label}
				</DropdownMenu.Item>
			{/each}
		</DropdownMenu.Content>
	</DropdownMenu.Root>
{/snippet}

{#snippet fstabTools(set: (next: string) => void)}
	{#if jail?.type === 'linux'}
		<Button
			type="button"
			variant="outline"
			size="sm"
			class="h-7 gap-1.5 text-xs {root ? '' : 'opacity-50'}"
			aria-disabled={root ? undefined : 'true'}
			title={root ? undefined : 'Its root path couldn’t be read'}
			onclick={() => root && set(generateSimpleLinuxFSTab(root))}
		>
			<span class="icon-[lucide--wand-sparkles] size-3.5" aria-hidden="true"></span>Add Linux Mounts
		</Button>
	{/if}
{/snippet}

{#if jail}
	<div class="grid gap-4 @3xl:grid-cols-2">
		<Panel title="Startup and Shutdown" icon="icon-[lucide--power]" divided>
			{#snippet aside()}
				<EditButton blocked={blocks.options} onclick={() => (editing = 'startup')} />
			{/snippet}
			<dl class="grid grid-cols-2 gap-x-6 gap-y-4 @xl:grid-cols-4">
				<Fact label="Start at Boot" value={jail.startAtBoot ? 'Yes' : 'No'} />
				<Fact label="Start Order" value={String(jail.startOrder)} muted={!jail.startAtBoot} />
				<Fact label="Command Timeout" value={count(jail.execTimeout, 'Second', 'Seconds')} />
				<Fact label="Wake on LAN">
					{jail.wol ? 'On' : 'Off'}
					{#if jail.wol && wolService === false}
						<span class="text-muted-foreground" title="Turn it on in System › Services">
							· Service Off</span
						>
					{/if}
				</Fact>
			</dl>
		</Panel>

		<Panel title="DNS" icon="icon-[lucide--globe]" divided>
			{#snippet aside()}
				<EditButton blocked={blocks.options} onclick={() => (editing = 'dns')} />
			{/snippet}
			{@render preview(jail.resolvConf, 'The base system’s own resolv.conf')}
		</Panel>

		<Panel title="Allowed Actions" icon="icon-[lucide--shield-check]" divided>
			{#snippet aside()}
				<EditButton blocked={blocks.host} onclick={() => (editing = 'allowed')} />
			{/snippet}
			{#if jail.allowedOptions.length === 0}
				<p class="text-muted-foreground text-sm">Only the jail defaults</p>
			{:else}
				<ul class="flex flex-wrap gap-1.5">
					{#each jail.allowedOptions as value (value)}
						<li class="bg-muted rounded px-1.5 text-xs leading-5" title={value}>
							{LABELS.get(value) ?? value}
						</li>
					{/each}
				</ul>
			{/if}
		</Panel>

		<Panel title="Lifecycle Hooks" icon="icon-[lucide--workflow]" divided>
			{#snippet aside()}
				<EditButton blocked={blocks.host} onclick={() => (editing = 'hooks')} />
			{/snippet}
			{#if hooks.length === 0}
				<p class="text-muted-foreground text-sm">None</p>
			{:else}
				<ul class="flex flex-wrap gap-1.5">
					{#each hooks as phase (phase.key)}
						<li class="bg-muted rounded px-1.5 text-xs leading-5" title={phase.description}>
							{phase.label.replace(/\s*\(.*\)$/, '')}
						</li>
					{/each}
				</ul>
			{/if}
		</Panel>

		<Panel title="Mounts" icon="icon-[lucide--folder-tree]" divided>
			{#snippet aside()}
				<EditButton blocked={blocks.host} onclick={() => (editing = 'fstab')} />
			{/snippet}
			{@render preview(jail.fstab, 'None')}
		</Panel>

		<Panel title="Extra Jail Settings" icon="icon-[lucide--terminal]" divided>
			{#snippet aside()}
				<EditButton blocked={blocks.host} onclick={() => (editing = 'additional')} />
			{/snippet}
			{@render preview(jail.additionalOptions, 'None')}
		</Panel>

		<Panel title="Metadata" icon="icon-[lucide--tags]" divided>
			{#snippet aside()}
				<EditButton blocked={blocks.options} onclick={() => (editing = 'metadata')} />
			{/snippet}
			<dl class="grid grid-cols-2 gap-x-6 gap-y-4">
				<Fact
					label="Metadata"
					value={lines(jail.metadataMeta).length
						? count(lines(jail.metadataMeta).length, 'Value', 'Values')
						: 'None'}
					muted={!lines(jail.metadataMeta).length}
				/>
				<Fact
					label="Environment"
					value={lines(jail.metadataEnv).length
						? count(lines(jail.metadataEnv).length, 'Variable', 'Variables')
						: 'None'}
					muted={!lines(jail.metadataEnv).length}
				/>
			</dl>
		</Panel>

		{#if !devfsOff}
			<Panel title="Device Rules" icon="icon-[lucide--hard-drive]" divided>
				{#snippet aside()}
					<EditButton blocked={blocks.host} onclick={() => (editing = 'devfs')} />
				{/snippet}
				{@render preview(jail.devfsRuleset, 'The default ruleset')}
			</Panel>
		{/if}
	</div>

	{#if editing === 'startup'}
		<Startup {hostname} {jail} onClose={() => (editing = null)} onSaved={saved} />
	{:else if editing === 'dns'}
		<Text
			title="DNS — {jail.name}"
			icon="icon-[lucide--globe]"
			description="The jail’s /etc/resolv.conf."
			label="resolv.conf"
			help="Written to the jail’s /etc/resolv.conf. Leave it empty to keep the base system’s own file."
			placeholder="resolv.conf"
			value={jail.resolvConf}
			done="DNS saved for {jail.name}"
			save={(value) => modifyResolvConf(ctId, value, { hostname })}
			tools={dnsTools}
			onClose={() => (editing = null)}
			onSaved={saved}
		/>
	{:else if editing === 'allowed'}
		<Allowed {hostname} {jail} {devfsOff} onClose={() => (editing = null)} onSaved={saved} />
	{:else if editing === 'fstab'}
		<Text
			title="Mounts — {jail.name}"
			icon="icon-[lucide--folder-tree]"
			description="Filesystems mounted when the jail starts."
			label="fstab"
			help={root
				? `fstab lines the host mounts when the jail starts, so mount points are host paths inside the jail’s root, ${root}. Linux jails usually need their own /dev, /proc and /sys mounts. Changes apply the next time it starts.`
				: 'fstab lines the host mounts when the jail starts, so mount points are host paths inside the jail’s root. Linux jails usually need their own /dev, /proc and /sys mounts. Changes apply the next time it starts.'}
			placeholder={root ? `proc  ${root}/proc  procfs  rw  0  0` : 'fstab'}
			value={jail.fstab}
			done="Mounts saved for {jail.name}"
			save={(value) => modifyFstab(ctId, value, { hostname })}
			tools={fstabTools}
			onClose={() => (editing = null)}
			onSaved={saved}
		/>
	{:else if editing === 'additional'}
		<Text
			title="Extra Jail Settings — {jail.name}"
			icon="icon-[lucide--terminal]"
			description="Lines added to the jail’s jail.conf block."
			label="Settings"
			help="Lines added as they are to the jail’s jail.conf block. Network settings belong in the Network tab. Changes apply the next time it starts."
			placeholder="Settings"
			value={jail.additionalOptions}
			done="Extra settings saved for {jail.name}"
			save={(value) => modifyAdditionalOptions(ctId, value, { hostname })}
			onClose={() => (editing = null)}
			onSaved={saved}
		/>
	{:else if editing === 'devfs'}
		<Text
			title="Device Rules — {jail.name}"
			icon="icon-[lucide--hard-drive]"
			description="The devfs rules for the jail’s /dev."
			label="Rules"
			help="devfs rules that decide which devices the jail sees in /dev. Leave it empty for the default ruleset. Changes apply the next time it starts."
			placeholder="Rules"
			value={jail.devfsRuleset}
			done="Device rules saved for {jail.name}"
			save={(value) => modifyDevFSRules(ctId, value, { hostname })}
			onClose={() => (editing = null)}
			onSaved={saved}
		/>
	{:else if editing === 'metadata'}
		<Metadata {hostname} {jail} onClose={() => (editing = null)} onSaved={saved} />
	{:else if editing === 'hooks'}
		<Hooks {hostname} {jail} onClose={() => (editing = null)} onSaved={saved} />
	{/if}
{:else}
	<div class="grid gap-4 @3xl:grid-cols-2" role="status">
		<span class="sr-only">Loading the jail</span>
		{#each [0, 1, 2, 3] as index (index)}
			<div class="bg-card space-y-3 rounded-lg border p-4">
				<span class="bg-muted block h-4 w-32 animate-pulse rounded-md" aria-hidden="true"></span>
				<span class="bg-muted block h-9 animate-pulse rounded-md" aria-hidden="true"></span>
			</div>
		{/each}
	</div>
{/if}
