<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import * as Select from '$lib/components/ui/select/index.js';
	import { onDestroy, untrack } from 'svelte';
	import Picker from '../../Datacenter/Permissions/Picker.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import { OS_OPTIONS } from '../Create/create';
	import Segmented from '../Spec/Segmented.svelte';
	import type { Row } from './images';
	import { pulls, startPull } from './pulls.svelte';

	let {
		hostname,
		pools,
		rows,
		onClose
	}: {
		hostname: string;
		pools: { name: string; blocked: string }[];
		rows: Row[];
		onClose: () => void;
	} = $props();

	const id = $props.id();
	const host = untrack(() => hostname);
	const usable = untrack(() => pools.filter((pool) => !pool.blocked));

	let image = $state('');
	let os = $state('');
	let pool = $state(usable.length === 1 ? usable[0].name : '');
	let attempted = $state(false);
	let saving = $state(false);
	let error = $state('');
	let detail = $state('');
	let closed = false;

	let options = $derived(
		[...new Set(rows.filter((row) => row.pool === pool).flatMap((row) => row.names))]
			.sort()
			.map((name) => ({ value: name, label: name }))
	);
	let imageIssue = $derived(
		!image.trim()
			? 'Required'
			: /\s/.test(image.trim())
				? 'No spaces'
				: pool && pulls.has(host, pool, image.trim())
					? 'Already being pulled'
					: ''
	);
	let poolIssue = $derived(pool ? '' : 'Required');

	onDestroy(() => (closed = true));

	async function submit() {
		attempted = true;
		if (saving || imageIssue || poolIssue) return;
		saving = true;
		error = '';
		detail = '';
		const outcome = await startPull(host, pool, image.trim(), os);
		if (closed) return;
		saving = false;
		if (outcome.error) {
			error = outcome.error;
			detail = outcome.detail;
			return;
		}
		onClose();
	}
</script>

<EditDialog
	title="Pull Image"
	icon="icon-[lucide--download]"
	description="Download an image from its registry to use for containers."
	{saving}
	changed={!(attempted && (imageIssue || poolIssue))}
	{error}
	{detail}
	action="Pull Image"
	busy="Starting…"
	onSubmit={() => void submit()}
	{onClose}
>
	<FieldBlock
		id="{id}-image"
		label="Image"
		help="A registry path and tag, for example ghcr.io/daemonless/redis:latest. Pick an image already on the pool to get the newest build of its tag. For a private registry, add a login under Containers › Registries first."
		error={attempted ? imageIssue : ''}
	>
		<Picker
			id="{id}-image"
			value={image}
			{options}
			placeholder="Choose or Type an Image"
			search="Search or type an image…"
			empty="No images on this pool yet. Type one to pull it."
			custom={(typed) => (/\s/.test(typed) ? '' : typed)}
			exact
			disabled={saving}
			invalid={attempted && Boolean(imageIssue)}
			onChange={(value) => (image = value)}
		/>
	</FieldBlock>
	<FieldBlock
		id="{id}-os"
		label="Image OS"
		help="Auto downloads the FreeBSD build of an image when it has one, and otherwise the Linux build."
		labelFor={false}
	>
		<Segmented
			label="Image OS"
			options={OS_OPTIONS}
			value={os}
			disabled={saving}
			onChange={(value) => (os = value)}
		/>
	</FieldBlock>
	{#if pools.length > 1}
		<FieldBlock
			id="{id}-pool"
			label="Pool"
			help="The pool the image is stored on. Containers can only use images on their own pool."
			error={attempted ? poolIssue : ''}
		>
			<Select.Root
				type="single"
				value={pool}
				disabled={saving}
				onValueChange={(value) => (pool = value)}
			>
				<Select.Trigger
					id="{id}-pool"
					class="bg-background h-9 w-full dark:hover:bg-input/30"
					aria-invalid={attempted && poolIssue ? true : undefined}
				>
					<span class="truncate {pool ? '' : 'text-muted-foreground'}">
						{pool || 'Choose a Pool'}
					</span>
				</Select.Trigger>
				<Select.Content class="z-60">
					{#each pools as entry (entry.name)}
						<Select.Item value={entry.name} label={entry.name} disabled={Boolean(entry.blocked)}>
							{entry.name}
							{#if entry.blocked}
								<span class="text-muted-foreground ml-auto text-xs">{entry.blocked}</span>
							{/if}
						</Select.Item>
					{/each}
				</Select.Content>
			</Select.Root>
		</FieldBlock>
	{/if}
</EditDialog>
