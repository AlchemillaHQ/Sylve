<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { getCPUInfoResult } from '$lib/api/info/cpu.js';
	import { getRAMInfoResult } from '$lib/api/info/ram';
	import Panel from '$lib/components/zen/Dashboard/Panel.svelte';
	import { allowed, hostDetail } from '$lib/stores/permissions.svelte';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { asResult, isAPIResponse } from '$lib/utils/http';
	import { onDestroy, onMount } from 'svelte';
	import EditButton from '../../VMs/VM/EditButton.svelte';
	import Fact from '../../VMs/VM/Fact.svelte';
	import { editBlock } from '../containers';
	import { getContainerPage } from './context';
	import Limit from './Limit.svelte';

	const page = getContainerPage();
	const { hostname, ocId } = page;
	const path = `/container/${ocId}`;
	const lifetime = new AbortController();

	let logicalCores = $state(0);
	let hostMemory = $state.raw<{ total: number; free: number } | null>(null);
	let editing = $state<'cpu' | 'memory' | null>(null);

	let container = $derived(page.container);
	let item = $derived(page.item);
	let live = $derived(page.live ?? undefined);

	async function load() {
		const options = { hostname, signal: lifetime.signal };
		const [cpu, ram] = await Promise.all([
			hostDetail(hostname, () => asResult(getCPUInfoResult(options)), null),
			hostDetail(hostname, () => asResult(getRAMInfoResult(options)), null)
		]);
		if (lifetime.signal.aborted) return;
		if (cpu && !isAPIResponse(cpu)) logicalCores = cpu.logicalCores;
		if (ram && !isAPIResponse(ram)) hostMemory = { total: ram.total, free: ram.free };
	}

	void load().catch(() => undefined);

	onMount(() => page.onRefresh(load));
	onDestroy(() => lifetime.abort());

	function count(value: number, one: string, many: string): string {
		return `${value} ${value === 1 ? one : many}`;
	}
</script>

{#snippet bar(className: string)}
	<span class="bg-muted block animate-pulse rounded-md {className}" aria-hidden="true"></span>
{/snippet}

{#if container && item}
	<div class="grid gap-4 @3xl:grid-cols-2">
		<Panel title="Processor" icon="icon-[lucide--cpu]" divided>
			{#snippet aside()}
				<EditButton
					blocked={editBlock(item, live, allowed('Guest.Config.CPU', path))}
					onclick={() => (editing = 'cpu')}
				/>
			{/snippet}
			<dl class="flex flex-wrap gap-x-6 gap-y-4">
				<Fact
					label="Limit"
					value={container.cores ? count(container.cores, 'Core', 'Cores') : 'No Limit'}
					muted={!container.cores}
				/>
				{#if logicalCores}
					<Fact label="This Node" value={count(logicalCores, 'Core', 'Cores')} />
				{/if}
			</dl>
		</Panel>

		<Panel title="Memory" icon="icon-[lucide--memory-stick]" divided>
			{#snippet aside()}
				<EditButton
					blocked={editBlock(item, live, allowed('Guest.Config.Memory', path))}
					onclick={() => (editing = 'memory')}
				/>
			{/snippet}
			<dl class="flex flex-wrap gap-x-6 gap-y-4">
				<Fact
					label="Limit"
					value={container.memory
						? formatBytesBinary(container.memory, { fallback: '0 B' })
						: 'No Limit'}
					muted={!container.memory}
				/>
				<Fact
					label="Shared Memory"
					value={container.shmSize || 'Podman Default'}
					muted={!container.shmSize}
					mono={Boolean(container.shmSize)}
				/>
				{#if hostMemory}
					<Fact
						label="This Node"
						value="{formatBytesBinary(hostMemory.total)} · {formatBytesBinary(
							hostMemory.free
						)} Free"
					/>
				{/if}
			</dl>
		</Panel>
	</div>

	{#if editing}
		<Limit
			{hostname}
			{container}
			kind={editing}
			{logicalCores}
			hostMemory={hostMemory?.total ?? null}
			onClose={() => (editing = null)}
			onSaved={() => void page.refresh()}
		/>
	{/if}
{:else}
	<div class="grid gap-4 @3xl:grid-cols-2" role="status">
		<span class="sr-only">Loading the container</span>
		{#each [['Processor', 'icon-[lucide--cpu]'], ['Memory', 'icon-[lucide--memory-stick]']] as [title, icon] (title)}
			<Panel {title} {icon} divided>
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
