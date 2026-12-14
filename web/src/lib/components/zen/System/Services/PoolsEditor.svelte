<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { updateUsablePools } from '$lib/api/system/settings';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import type { Zpool } from '$lib/types/zfs/pool';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { onDestroy, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import Dot from '../../Datacenter/Backups/Dot.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import { poolsProblem, poolState, poolTone } from './services';

	let {
		hostname,
		used,
		pools,
		onClose,
		onSaved
	}: {
		hostname: string;
		used: string[];
		pools: Zpool[];
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const host = untrack(() => hostname);
	const initial = untrack(() => used);
	const rows = untrack(() => [
		...pools.map((pool) => ({ name: pool.name, pool: pool as Zpool | null })),
		...used
			.filter((name) => !pools.some((pool) => pool.name === name))
			.map((name) => ({ name, pool: null as Zpool | null }))
	]);

	const picked = new SvelteSet<string>(initial);
	let attempted = $state(false);
	let saving = $state(false);
	let error = $state('');
	let closed = false;

	let empty = $derived(picked.size === 0);
	let unchanged = $derived(
		picked.size === initial.length && initial.every((name) => picked.has(name))
	);

	onDestroy(() => (closed = true));

	async function save() {
		attempted = true;
		if (saving || empty) return;
		if (unchanged) {
			onClose();
			return;
		}
		saving = true;
		error = '';
		try {
			const names = rows.map((row) => row.name).filter((name) => picked.has(name));
			const result = await updateUsablePools(names, host);
			if (closed) return;
			if (result.status !== 'success') {
				error = poolsProblem(result);
				return;
			}
			toast.success('Saved the pools Sylve uses', { position: 'bottom-center' });
			onSaved();
			onClose();
		} catch {
			if (!closed) error = 'Sylve couldn’t be reached.';
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title="ZFS Pools"
	icon="icon-[bi--hdd-stack-fill]"
	description="Pick the pools Sylve may keep guests, templates and downloads on. Sylve can only stop using a pool once nothing of its own is on it."
	{saving}
	changed={!(attempted && empty)}
	{error}
	onSubmit={() => void save()}
	{onClose}
>
	<fieldset class="grid gap-2" aria-describedby={attempted && empty ? `${id}-error` : undefined}>
		<legend class="sr-only">Pools</legend>
		{#each rows as row (row.name)}
			<label
				class="hover:bg-muted/50 flex min-h-11 cursor-pointer items-center gap-3 rounded-md border px-3 py-2 {saving
					? 'pointer-events-none opacity-60'
					: ''}"
			>
				<Checkbox
					checked={picked.has(row.name)}
					disabled={saving}
					onCheckedChange={(value) => {
						if (value === true) picked.add(row.name);
						else picked.delete(row.name);
					}}
				/>
				<span class="min-w-0 flex-1 truncate font-medium">{row.name}</span>
				{#if row.pool}
					<span class="text-muted-foreground flex shrink-0 items-center gap-2 text-xs">
						<Dot tone={poolTone(row.pool)} />
						{poolState(row.pool)} · {formatBytesBinary(row.pool.size)}
					</span>
				{:else}
					<span class="text-muted-foreground shrink-0 text-xs">Not Imported</span>
				{/if}
			</label>
		{/each}
	</fieldset>
	{#if attempted && empty}
		<p id="{id}-error" class="text-destructive -mt-2 text-xs">Pick at least one pool.</p>
	{/if}
</EditDialog>
