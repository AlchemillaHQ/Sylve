<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { Button } from '$lib/components/ui/button/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import type { ActiveDirectory } from '$lib/types/directory-services';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import Segmented from '../../Containers/Spec/Segmented.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import Toggle from '../../VMs/Create/Toggle.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import {
		BACKENDS,
		inputOf,
		netbiosProblem,
		overlapping,
		rangeLabel,
		rangeProblem,
		save,
		schemaLabel,
		SCHEMAS
	} from './ad';

	let {
		hostname,
		ad,
		onClose,
		onSaved
	}: {
		hostname: string;
		ad: ActiveDirectory;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	type Row = {
		key: number;
		domain: string;
		backend: 'rid' | 'ad';
		low: string;
		high: string;
		schema: string;
		saved: boolean;
	};

	const id = $props.id();
	const host = untrack(() => hostname);
	const current = untrack(() => ad);
	const locked = current.joined || current.sharePrincipalsInUse;
	const lockReason = current.joined
		? 'Leave the domain to change it'
		: 'Remove domain accounts from share permissions to change it';
	let closed = false;
	let next = 0;

	let backend = $state(current.idmapBackend);
	let low = $state(String(current.rangeLow));
	let high = $state(String(current.rangeHigh));
	let schema = $state(current.idmapSchema || 'rfc2307');
	let allowTrusted = $state(current.allowTrustedDomains);
	let rows = $state<Row[]>(
		current.trustedDomains.map((mapping) => ({
			key: next++,
			domain: mapping.domain,
			backend: mapping.backend,
			low: String(mapping.rangeLow),
			high: String(mapping.rangeHigh),
			schema: mapping.schema || 'rfc2307',
			saved: true
		}))
	);
	let attempted = $state(false);
	let saving = $state(false);
	let error = $state('');

	let autorid = $derived(backend === 'autorid');
	let primaryIssue = $derived(rangeProblem(low, high, autorid));
	let rowIssues = $derived(
		rows.map((row, index) => {
			const domain = row.domain.trim().toUpperCase();
			const name = netbiosProblem(domain, true);
			if (name) return name === 'Required' ? 'Enter the domain’s NetBIOS name' : name;
			if (domain === current.workgroup) return `${domain} is this node’s own domain`;
			if (rows.some((other, j) => j < index && other.domain.trim().toUpperCase() === domain)) {
				return `${domain} is mapped twice`;
			}
			return rangeProblem(row.low, row.high);
		})
	);
	let overlap = $derived(
		primaryIssue || rowIssues.some(Boolean)
			? ''
			: overlapping([
					{
						domain: current.workgroup || 'This domain',
						rangeLow: Number(low),
						rangeHigh: Number(high)
					},
					...(autorid
						? []
						: rows.map((row) => ({
								domain: row.domain.trim().toUpperCase(),
								rangeLow: Number(row.low),
								rangeHigh: Number(row.high)
							})))
				])
	);
	let valid = $derived(
		!primaryIssue && !overlap && (autorid || (!rowIssues.some(Boolean) && rows.length <= 32))
	);
	let trusted = $derived(
		autorid
			? []
			: rows.map((row) => ({
					domain: row.domain.trim().toUpperCase(),
					backend: row.backend,
					rangeLow: Number(row.low),
					rangeHigh: Number(row.high),
					schema: row.backend === 'ad' ? row.schema : 'rfc2307'
				}))
	);
	let changed = $derived(
		backend !== current.idmapBackend ||
			Number(low) !== current.rangeLow ||
			Number(high) !== current.rangeHigh ||
			(backend === 'ad' && schema !== current.idmapSchema) ||
			(autorid && allowTrusted !== current.allowTrustedDomains) ||
			JSON.stringify(trusted) !==
				JSON.stringify(
					autorid
						? []
						: current.trustedDomains.map((mapping) => ({
								...mapping,
								schema: mapping.backend === 'ad' ? mapping.schema : 'rfc2307'
							}))
				)
	);

	onDestroy(() => (closed = true));

	function add() {
		const top = Math.max(
			Number(high) || 0,
			...rows.map((row) => Number(row.high) || 0),
			1_999_999_999
		);
		const start = top + 1 <= 2_047_483_647 ? top + 1 : 2_000_000_000;
		rows.push({
			key: next++,
			domain: '',
			backend: 'rid',
			low: String(start),
			high: String(Math.min(start + 99_999_999, 2_147_483_647)),
			schema: 'rfc2307',
			saved: false
		});
	}

	async function submit() {
		attempted = true;
		if (saving || !valid || !changed) return;
		saving = true;
		error = '';
		const failure = await save(
			{
				...inputOf(current),
				idmapBackend: backend,
				rangeLow: Number(low),
				rangeHigh: Number(high),
				idmapSchema: backend === 'ad' ? schema : current.idmapSchema || 'rfc2307',
				allowTrustedDomains: autorid ? allowTrusted : trusted.length > 0,
				trustedDomains: trusted
			},
			host
		);
		if (closed) return;
		saving = false;
		if (failure) {
			error = failure;
			return;
		}
		toast.success('Saved the identity mapping', { position: 'bottom-center' });
		onSaved();
		onClose();
	}
</script>

<EditDialog
	title="Edit Identity Mapping"
	icon="icon-[lucide--fingerprint]"
	description="How domain accounts get Unix user and group IDs on this node."
	{saving}
	changed={changed && !(attempted && !valid)}
	{error}
	size="sm:max-w-3xl"
	onSubmit={() => void submit()}
	{onClose}
>
	<FieldBlock
		id="{id}-backend"
		label="Backend"
		help={BACKENDS.find((entry) => entry.value === backend)?.help ?? ''}
		labelFor={false}
	>
		<div title={locked ? lockReason : undefined}>
			<Segmented
				label="Backend"
				options={BACKENDS.map((entry) => ({ value: entry.value, label: entry.label }))}
				value={backend}
				disabled={saving || locked}
				onChange={(value) => (backend = value as ActiveDirectory['idmapBackend'])}
			/>
		</div>
	</FieldBlock>
	<div class="grid gap-4 {backend === 'ad' ? 'sm:grid-cols-3' : 'sm:grid-cols-2'}">
		<FieldBlock
			id="{id}-low"
			label="First ID"
			help="The lowest Unix ID given to this domain’s accounts. From 1,000,000."
			error={attempted ? primaryIssue : ''}
		>
			<Input
				id="{id}-low"
				bind:value={low}
				inputmode="numeric"
				placeholder="First ID"
				class="font-mono placeholder:font-sans"
				disabled={saving || locked}
				title={locked ? lockReason : undefined}
				aria-invalid={attempted && primaryIssue ? true : undefined}
			/>
		</FieldBlock>
		<FieldBlock
			id="{id}-high"
			label="Last ID"
			help="The highest Unix ID given to this domain’s accounts. Up to 2,147,483,647."
		>
			<Input
				id="{id}-high"
				bind:value={high}
				inputmode="numeric"
				placeholder="Last ID"
				class="font-mono placeholder:font-sans"
				disabled={saving || locked}
				title={locked ? lockReason : undefined}
			/>
		</FieldBlock>
		{#if backend === 'ad'}
			<FieldBlock
				id="{id}-schema"
				label="Schema"
				help="Which Unix attributes the directory stores IDs in."
			>
				<Select.Root
					type="single"
					value={schema}
					disabled={saving || locked}
					onValueChange={(value) => (schema = value)}
				>
					<Select.Trigger id="{id}-schema" class="bg-background h-9 w-full dark:hover:bg-input/30">
						{schemaLabel(schema)}
					</Select.Trigger>
					<Select.Content class="z-60">
						{#each SCHEMAS as option (option.value)}
							<Select.Item value={option.value} label={option.label}>{option.label}</Select.Item>
						{/each}
					</Select.Content>
				</Select.Root>
			</FieldBlock>
		{/if}
	</div>

	{#if autorid}
		<Toggle
			id="{id}-trusted"
			label="Include Trusted Domains"
			help="Let accounts from domains the main domain trusts sign in too. AUTORID gives each one its own ID range automatically."
			checked={allowTrusted}
			disabled={saving}
			onChange={(value) => (allowTrusted = value)}
		/>
	{:else}
		<div class="space-y-2">
			<div class="flex items-center justify-between gap-2">
				<p class="text-sm font-medium">Trusted Domains</p>
				<Button
					type="button"
					variant="outline"
					size="sm"
					class="h-7 gap-1.5 text-xs"
					disabled={saving || rows.length >= 32}
					onclick={add}
				>
					<span class="icon-[lucide--plus] size-3.5" aria-hidden="true"></span>
					Add Trusted Domain
				</Button>
			</div>
			{#if rows.length === 0}
				<p class="text-muted-foreground rounded-md border border-dashed px-3 py-3 text-sm">
					None. Only accounts from {current.domain || 'the domain'} can sign in.
				</p>
			{:else}
				<div class="space-y-2">
					{#each rows as row, index (row.key)}
						{@const fixed = locked && row.saved}
						{@const issue = attempted ? rowIssues[index] : ''}
						{#if fixed}
							<div
								class="bg-muted/40 flex flex-wrap items-center gap-x-3 gap-y-1 rounded-md border px-3 py-2 text-sm"
								title={current.joined
									? 'Saved mappings can’t change while joined'
									: 'Saved mappings can’t change while shares use domain accounts'}
							>
								<span class="icon-[lucide--lock] text-muted-foreground size-3.5" aria-hidden="true"
								></span>
								<span class="font-mono">{row.domain}</span>
								<span class="text-muted-foreground">
									{row.backend === 'ad' ? `AD Attributes (${schemaLabel(row.schema)})` : 'RID'}
								</span>
								<span class="text-muted-foreground ml-auto font-mono text-xs">
									{rangeLabel(Number(row.low), Number(row.high))}
								</span>
							</div>
						{:else}
							<div class="space-y-1 rounded-md border p-2">
								<div
									class="grid gap-2 sm:grid-cols-[minmax(0,1fr)_8.5rem_minmax(0,1fr)_minmax(0,1fr)_auto]"
								>
									<Input
										bind:value={row.domain}
										placeholder="NetBIOS Name"
										aria-label="Trusted domain {index + 1}"
										class="font-mono uppercase placeholder:font-sans placeholder:normal-case"
										disabled={saving}
									/>
									<Select.Root
										type="single"
										value={row.backend === 'ad' ? `ad:${row.schema}` : 'rid'}
										disabled={saving}
										onValueChange={(value) => {
											if (value === 'rid') row.backend = 'rid';
											else {
												row.backend = 'ad';
												row.schema = value.slice(3);
											}
										}}
									>
										<Select.Trigger
											class="bg-background h-9 w-full dark:hover:bg-input/30"
											aria-label="Backend for trusted domain {index + 1}"
										>
											<span class="truncate">
												{row.backend === 'ad' ? `AD (${schemaLabel(row.schema)})` : 'RID'}
											</span>
										</Select.Trigger>
										<Select.Content class="z-60">
											<Select.Item value="rid" label="RID">RID</Select.Item>
											{#each SCHEMAS as option (option.value)}
												<Select.Item value="ad:{option.value}" label="AD ({option.label})">
													AD Attributes ({option.label})
												</Select.Item>
											{/each}
										</Select.Content>
									</Select.Root>
									<Input
										bind:value={row.low}
										inputmode="numeric"
										placeholder="First ID"
										aria-label="First ID for trusted domain {index + 1}"
										class="font-mono placeholder:font-sans"
										disabled={saving}
									/>
									<Input
										bind:value={row.high}
										inputmode="numeric"
										placeholder="Last ID"
										aria-label="Last ID for trusted domain {index + 1}"
										class="font-mono placeholder:font-sans"
										disabled={saving}
									/>
									<Button
										type="button"
										variant="outline"
										size="icon"
										class="size-9 shrink-0"
										disabled={saving}
										onclick={() => rows.splice(index, 1)}
										aria-label="Remove trusted domain {index + 1}"
									>
										<span class="icon-[lucide--trash-2] size-4" aria-hidden="true"></span>
									</Button>
								</div>
								{#if issue}
									<p class="text-destructive text-xs">{issue}</p>
								{/if}
							</div>
						{/if}
					{/each}
				</div>
			{/if}
		</div>
	{/if}

	{#if attempted && overlap}
		<p class="text-destructive text-xs">ID ranges can’t overlap: {overlap}.</p>
	{/if}
	<p class="text-muted-foreground text-xs leading-5">
		{current.joined
			? 'While joined, only new trusted domains can be added; leave the domain to change the rest.'
			: locked
				? 'While shares use domain accounts, only new trusted domains can be added; remove those accounts from share permissions to change the rest.'
				: 'Keep these the same on every node that shares files, or the same account gets different IDs.'}
		{#if autorid}
			Keep AUTORID’s mapping database when restoring or moving this node.
		{/if}
	</p>
</EditDialog>
