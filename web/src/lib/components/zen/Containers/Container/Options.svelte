<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import Panel from '$lib/components/zen/Dashboard/Panel.svelte';
	import { allowed } from '$lib/stores/permissions.svelte';
	import EditButton from '../../VMs/VM/EditButton.svelte';
	import Fact from '../../VMs/VM/Fact.svelte';
	import { editBlock, isRunning } from '../containers';
	import { RESTARTS } from '../Create/create';
	import AutoSnapshot from './AutoSnapshot.svelte';
	import { getContainerPage } from './context';
	import type { Section } from './edit';
	import General from './General.svelte';
	import SpecDialog from './SpecDialog.svelte';
	import Startup from './Startup.svelte';

	const page = getContainerPage();
	const { hostname, ocId } = page;
	const path = `/container/${ocId}`;

	let editing = $state<Section | 'general' | 'startup' | 'snapshots' | null>(null);

	let container = $derived(page.container);
	let item = $derived(page.item);
	let live = $derived(page.live ?? undefined);
	let running = $derived(item ? isRunning(item) : false);

	function block(...privileges: string[]): string {
		if (!item) return 'Loading…';
		return editBlock(
			item,
			live,
			privileges.some((privilege) => allowed(privilege, path))
		);
	}

	function count(value: number, one: string, many: string): string {
		return `${value} ${value === 1 ? one : many}`;
	}
</script>

{#snippet chips(values: string[], empty: string, mono = true)}
	{#if values.length === 0}
		<span class="text-muted-foreground">{empty}</span>
	{:else}
		<ul class="flex flex-wrap gap-1.5">
			{#each values as value, index (index)}
				<li
					class="bg-muted max-w-full truncate rounded px-1.5 text-xs leading-5 {mono
						? 'font-mono'
						: ''}"
					title={value}
				>
					{value}
				</li>
			{/each}
		</ul>
	{/if}
{/snippet}

{#snippet bar(className: string)}
	<span class="bg-muted block animate-pulse rounded-md {className}" aria-hidden="true"></span>
{/snippet}

{#if container && item}
	<div class="grid gap-4 @3xl:grid-cols-2">
		<Panel title="General" icon="icon-[lucide--info]" divided>
			{#snippet aside()}
				<EditButton blocked={block('Guest.Config.Options')} onclick={() => (editing = 'general')} />
			{/snippet}
			<dl class="grid grid-cols-2 gap-x-6 gap-y-4">
				<Fact
					label="Display Name"
					value={container.title || 'Same as Name'}
					muted={!container.title}
				/>
				<Fact label="Name" value={container.name} mono />
				<Fact
					label="Description"
					value={container.description.trim() || 'None'}
					muted={!container.description.trim()}
					class="col-span-full whitespace-pre-wrap"
				/>
			</dl>
		</Panel>

		<Panel title="Startup" icon="icon-[lucide--power]" divided>
			{#snippet aside()}
				<EditButton blocked={block('Guest.Config.Options')} onclick={() => (editing = 'startup')} />
			{/snippet}
			<dl class="grid grid-cols-2 gap-x-6 gap-y-4">
				<Fact label="Start at Boot" value={container.startAtBoot ? 'Yes' : 'No'} />
				<Fact
					label="Start Order"
					value={String(container.startOrder)}
					muted={!container.startAtBoot}
				/>
			</dl>
		</Panel>

		<Panel title="Image" icon="icon-[lucide--layers]" divided>
			{#snippet aside()}
				<EditButton blocked={block('Guest.Allocate')} onclick={() => (editing = 'image')} />
			{/snippet}
			<dl class="grid grid-cols-2 gap-x-6 gap-y-4">
				<Fact label="Image" class="col-span-full">
					<span class="block font-mono break-all">{container.image}</span>
				</Fact>
				<Fact
					label="Image OS"
					value={container.os === 'freebsd'
						? 'FreeBSD'
						: container.os === 'linux'
							? 'Linux'
							: 'Auto'}
				/>
				<Fact
					label="Updates"
					value={container.updateDigest ? 'Newer Build Available' : 'Up to Date'}
				/>
			</dl>
		</Panel>

		<Panel title="Environment" icon="icon-[lucide--variable]" divided>
			{#snippet aside()}
				<EditButton
					blocked={block('Guest.Config.Options')}
					onclick={() => (editing = 'environment')}
				/>
			{/snippet}
			<div class="grid gap-2">
				{@render chips(
					container.env.map((entry) => entry.name),
					'None. The image’s own defaults apply.'
				)}
				{#if container.env.length}
					<p class="text-muted-foreground text-xs">
						{count(container.env.length, 'variable', 'variables')}. Values show when you edit them.
					</p>
				{/if}
			</div>
		</Panel>

		<Panel title="Command" icon="icon-[lucide--terminal]" divided>
			{#snippet aside()}
				<EditButton blocked={block('Guest.Config.Options')} onclick={() => (editing = 'command')} />
			{/snippet}
			<dl class="grid grid-cols-2 gap-x-6 gap-y-4">
				<Fact
					label="Command"
					value={container.command.join(' ') || 'Image Default'}
					muted={!container.command.length}
					mono={container.command.length > 0}
					class="col-span-full break-all"
				/>
				<Fact
					label="Entrypoint"
					value={container.entrypoint.join(' ') || 'Image Default'}
					muted={!container.entrypoint.length}
					mono={container.entrypoint.length > 0}
					class="col-span-full break-all"
				/>
				<Fact
					label="Working Directory"
					value={container.workDir || 'Image Default'}
					muted={!container.workDir}
					mono={Boolean(container.workDir)}
				/>
				<Fact
					label="User"
					value={container.user || 'Image Default'}
					muted={!container.user}
					mono={Boolean(container.user)}
				/>
				<Fact
					label="Shared Memory"
					value={container.shmSize || 'Podman Default'}
					muted={!container.shmSize}
					mono={Boolean(container.shmSize)}
				/>
			</dl>
		</Panel>

		<Panel title="Restart and Stop" icon="icon-[lucide--rotate-ccw]" divided>
			{#snippet aside()}
				<EditButton blocked={block('Guest.Config.Options')} onclick={() => (editing = 'restart')} />
			{/snippet}
			<dl class="grid grid-cols-2 gap-x-6 gap-y-4">
				<Fact
					label="Restart Policy"
					value={(RESTARTS.find((entry) => entry.value === container.restart)?.label ??
						container.restart) +
						(container.restart === 'on-failure'
							? ` · ${container.restartRetries ? count(container.restartRetries, 'Retry', 'Retries') : 'No Retry Limit'}`
							: '')}
				/>
				<Fact label="Stop Timeout" value={count(container.stopTimeout, 'Second', 'Seconds')} />
			</dl>
		</Panel>

		<Panel title="Snapshots" icon="icon-[lucide--camera]" class="@3xl:col-span-2" divided>
			{#snippet aside()}
				<EditButton
					blocked={block('Guest.Config.Options')}
					onclick={() => (editing = 'snapshots')}
				/>
			{/snippet}
			<dl class="grid grid-cols-2 gap-x-6 gap-y-4">
				<Fact
					label="Before Image Updates"
					value={container.autoSnapshot ? 'Taken · Last 3 Kept' : 'Not Taken'}
					muted={!container.autoSnapshot}
				/>
				<Fact label="Covers" value={container.stack ? 'The Whole Stack' : 'This Container'} />
			</dl>
		</Panel>

		<Panel title="Device Rules" icon="icon-[lucide--hard-drive]" class="@3xl:col-span-2" divided>
			{#snippet aside()}
				<EditButton blocked={block('Guest.Config.Options')} onclick={() => (editing = 'devfs')} />
			{/snippet}
			{#if container.devfsRuleset.trim()}
				<pre
					class="bg-muted/40 overflow-x-auto rounded-md border p-3 font-mono text-xs leading-5 whitespace-pre-wrap">{container.devfsRuleset.trim()}</pre>
			{:else}
				<p class="text-muted-foreground text-sm">Default container ruleset</p>
			{/if}
		</Panel>

		<Panel title="Advanced" icon="icon-[lucide--shield-check]" class="@3xl:col-span-2" divided>
			{#snippet aside()}
				<EditButton
					blocked={block('Guest.Config.Network', 'Guest.Config.Memory', 'Guest.Config.Options')}
					onclick={() => (editing = 'advanced')}
				/>
			{/snippet}
			<dl class="grid grid-cols-2 gap-x-6 gap-y-4">
				<Fact label="Jail Permissions" class="col-span-full">
					{@render chips(
						Object.entries(container.annotations).map(
							([key, value]) => `${key.replace(/^org\.freebsd\.jail\./, '')}=${value}`
						),
						'None'
					)}
				</Fact>
				<Fact label="Extra Hosts">
					{@render chips(container.extraHosts, 'None')}
				</Fact>
			</dl>
		</Panel>
	</div>

	{#if editing === 'general'}
		<General
			{hostname}
			{container}
			{running}
			onClose={() => (editing = null)}
			onSaved={() => void page.refresh()}
		/>
	{:else if editing === 'startup'}
		<Startup
			{hostname}
			{container}
			onClose={() => (editing = null)}
			onSaved={() => void page.refresh()}
		/>
	{:else if editing === 'snapshots'}
		<AutoSnapshot
			{hostname}
			{container}
			onClose={() => (editing = null)}
			onSaved={() => void page.refresh()}
		/>
	{:else if editing}
		<SpecDialog
			{hostname}
			{container}
			section={editing}
			{running}
			onClose={() => (editing = null)}
			onSaved={() => void page.refresh()}
		/>
	{/if}
{:else}
	<div class="grid gap-4 @3xl:grid-cols-2" role="status">
		<span class="sr-only">Loading the container</span>
		{#each ['General', 'Startup', 'Image', 'Environment'] as title (title)}
			<Panel {title} icon="icon-[lucide--info]" divided>
				<div class="flex gap-6">
					{#each [0, 1] as index (index)}
						<div class="grid gap-1.5">
							{@render bar('h-3 w-16')}
							{@render bar('h-4 w-24')}
						</div>
					{/each}
				</div>
			</Panel>
		{/each}
	</div>
{/if}
