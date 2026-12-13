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
	import Toggle from '../../../VMs/Create/Toggle.svelte';
	import EditButton from '../../../VMs/VM/EditButton.svelte';
	import Fact from '../../../VMs/VM/Fact.svelte';
	import { editBlock, isRunning } from '../../jails';
	import { getJailPage } from '../context';
	import Limits from './Limits.svelte';
	import Memory from './Memory.svelte';
	import Processor from './Processor.svelte';

	const page = getJailPage();
	const { hostname, ctId } = page;
	const path = `/jail/${ctId}`;
	const lifetime = new AbortController();

	let logicalCores = $state(0);
	let hostMemory = $state.raw<{ total: number; free: number } | null>(null);
	let editing = $state<'processor' | 'memory' | null>(null);
	let switching = $state<boolean | null>(null);

	let jail = $derived(page.jail);
	let live = $derived(page.live ?? undefined);
	let limited = $derived(Boolean(jail?.resourceLimits));
	let blocks = $derived.by(() => {
		const cpu = editBlock(live, allowed('Guest.Config.CPU', path));
		const memory = editBlock(live, allowed('Guest.Config.Memory', path));
		const off = 'Turn on resource limits first';
		return {
			limits: cpu,
			processor: cpu || (limited ? '' : off),
			memory: memory || (limited ? '' : off)
		};
	});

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

{#if jail}
	<div class="grid gap-4 @3xl:grid-cols-2">
		<div class="bg-card rounded-md @3xl:col-span-2">
			<Toggle
				id="jail-{ctId}-limits"
				label="Limit Resources"
				help="Without limits, the jail can use every core and all the memory on this node. Turning them on starts it at 1 core and 1 GiB, and applies right away."
				checked={switching ?? limited}
				disabled={switching !== null}
				blocked={blocks.limits}
				onChange={(value) => (switching = value)}
			/>
		</div>

		<Panel title="Processor" icon="icon-[lucide--cpu]" divided>
			{#snippet aside()}
				<EditButton blocked={blocks.processor} onclick={() => (editing = 'processor')} />
			{/snippet}
			<dl class="flex flex-wrap gap-x-6 gap-y-4">
				<Fact
					label="Cores"
					value={limited ? count(jail.cores, 'Core', 'Cores') : 'No Limit'}
					muted={!limited}
				/>
				{#if limited && jail.cpuSet.length}
					<Fact label="Runs On" value={jail.cpuSet.map((core) => `CPU ${core}`).join(', ')} />
				{/if}
				{#if logicalCores}
					<Fact label="This Node" value={count(logicalCores, 'Core', 'Cores')} />
				{/if}
			</dl>
		</Panel>

		<Panel title="Memory" icon="icon-[lucide--memory-stick]" divided>
			{#snippet aside()}
				<EditButton blocked={blocks.memory} onclick={() => (editing = 'memory')} />
			{/snippet}
			<dl class="flex flex-wrap gap-x-6 gap-y-4">
				<Fact
					label="Limit"
					value={limited ? formatBytesBinary(jail.memory, { fallback: '0 B' }) : 'No Limit'}
					muted={!limited}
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

	{#if switching !== null}
		<Limits
			{hostname}
			{jail}
			enable={switching}
			running={isRunning(live)}
			onClose={() => (switching = null)}
			onSaved={() => void page.refresh()}
		/>
	{/if}

	{#if editing === 'processor'}
		<Processor
			{hostname}
			{jail}
			{logicalCores}
			running={isRunning(live)}
			onClose={() => (editing = null)}
			onSaved={() => void page.refresh()}
		/>
	{:else if editing === 'memory'}
		<Memory
			{hostname}
			{jail}
			hostTotal={hostMemory?.total ?? null}
			running={isRunning(live)}
			onClose={() => (editing = null)}
			onSaved={() => void page.refresh()}
		/>
	{/if}
{:else}
	<div class="grid gap-4 @3xl:grid-cols-2" role="status">
		<span class="sr-only">Loading the jail</span>
		<div class="@3xl:col-span-2">{@render bar('h-9 w-full')}</div>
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
