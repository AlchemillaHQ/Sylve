<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { getCatalogTemplate } from '$lib/api/container/catalog';
	import { updateContainer } from '$lib/api/container/container';
	import {
		getContainerImages,
		getContainerNetworks,
		getMountableDatasets,
		getUsedPorts
	} from '$lib/api/container/resources';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import {
		containerTitle,
		type ContainerDetail,
		type ContainerNetwork,
		type UsedPort
	} from '$lib/types/container/container';
	import { isAPIResponse } from '$lib/utils/http';
	import { onDestroy, onMount, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import { typing } from '../../typing.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import { suggestionsOf } from '../Create/catalog';
	import {
		createError,
		problems,
		type Context,
		type Field,
		type Suggestion
	} from '../Create/create';
	import Advanced from '../Spec/Advanced.svelte';
	import Command from '../Spec/Command.svelte';
	import Devfs from '../Spec/Devfs.svelte';
	import Environment from '../Spec/Environment.svelte';
	import Image from '../Spec/Image.svelte';
	import Network from '../Spec/Network.svelte';
	import Restart from '../Spec/Restart.svelte';
	import Storage from '../Spec/Storage.svelte';
	import { draftFromContainer, sectionChanged, sectionSpec, SECTIONS, type Section } from './edit';

	let {
		hostname,
		container,
		section,
		running,
		onClose,
		onSaved
	}: {
		hostname: string;
		container: ContainerDetail;
		section: Section;
		running: boolean;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const lifetime = new AbortController();
	const target = untrack(() => container);
	const part = untrack(() => section);
	const live = untrack(() => running);
	const meta = SECTIONS[part];
	const hostAdmin = allowed('Sys.Modify', nodePath(untrack(() => hostname)));

	let draft = $state(draftFromContainer(target));
	let networks = $state.raw<ContainerNetwork[] | null>(null);
	let usedPorts = $state.raw<UsedPort[]>([]);
	let datasets = $state.raw<string[]>([]);
	let images = $state.raw<string[]>([]);
	let suggestions = $state.raw<Suggestion[]>([]);
	let app = $state('');
	const touched = new SvelteSet<Field>();
	let attempted = $state(false);
	let saving = $state(false);
	let error = $state('');
	let detail = $state('');
	let serverErrors = $state<Partial<Record<Field, { message: string; value: string }>>>({});

	let context = $derived<Context>({
		names: new Set(),
		ids: new Set(),
		pools: [{ name: target.pool, free: 0, blocked: '' }],
		networks: networks ?? [],
		hostAdmin,
		logicalCores: 0
	});
	let issues = $derived.by(() => {
		const all = problems(draft, context, Boolean(target.stack));
		if (networks === null) delete all.network;
		return Object.fromEntries(
			meta.fields.filter((field) => all[field]).map((field) => [field, all[field]])
		) as Partial<Record<Field, string>>;
	});
	let valid = $derived(Object.keys(issues).length === 0);
	let spec = $derived(sectionSpec(target, draft, part));
	let changed = $derived(sectionChanged(target, spec, part));

	onMount(async () => {
		const signal = lifetime.signal;
		if (part === 'network') {
			const [list, ports] = await Promise.all([
				getContainerNetworks(hostname).catch(() => []),
				getUsedPorts(hostname, target.ocId).catch(() => [])
			]);
			if (signal.aborted) return;
			networks = list;
			usedPorts = ports;
		} else if (part === 'storage') {
			const [list, template] = await Promise.all([
				getMountableDatasets(hostname).catch(() => []),
				target.catalogApp
					? getCatalogTemplate(
							target.catalogApp.split('/')[0],
							target.catalogApp.split('/')[1] ?? '',
							hostname
						).catch(() => null)
					: Promise.resolve(null)
			]);
			if (signal.aborted) return;
			datasets = list;
			if (template && !isAPIResponse(template)) {
				suggestions = suggestionsOf(template);
				app = template.app.name;
			}
		} else if (part === 'image') {
			const list = await getContainerImages(target.pool, hostname).catch(() => []);
			if (signal.aborted) return;
			images = [...new Set(list.flatMap((entry) => entry.names))].sort();
		}
	});

	onDestroy(() => lifetime.abort());

	function problem(field: Field): string {
		const server = serverErrors[field];
		if (server && server.value === JSON.stringify(draft[field])) return server.message;
		const issue = issues[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return touched.has(field) && issue !== 'Required' ? issue : '';
	}

	function touch(field: Field) {
		touched.add(field);
	}

	async function save() {
		attempted = true;
		if (saving || !changed || !valid) return;
		saving = true;
		error = '';
		detail = '';
		try {
			const result = await updateContainer(target.ocId, spec, hostname);
			if (lifetime.signal.aborted) return;
			if (isAPIResponse(result)) {
				const problem = createError(result);
				if (problem.field && meta.fields.includes(problem.field)) {
					serverErrors[problem.field] = {
						message: problem.message,
						value: JSON.stringify(draft[problem.field])
					};
				} else {
					error = problem.message;
					detail = problem.detail;
				}
				return;
			}
			toast.success(`Applying the changes to ${containerTitle(target)}…`, {
				position: 'bottom-center'
			});
			onSaved();
			onClose();
		} catch {
			if (!lifetime.signal.aborted) error = 'The changes couldn’t be saved.';
		} finally {
			if (!lifetime.signal.aborted) saving = false;
		}
	}
</script>

<EditDialog
	title={meta.title}
	icon={meta.icon}
	description="Change the container’s settings. Saving recreates it."
	{saving}
	changed={changed && !(attempted && !valid)}
	{error}
	{detail}
	size={meta.wide ? 'sm:max-w-2xl' : 'sm:max-w-lg'}
	action="Save and Recreate"
	busy="Saving…"
	onSubmit={() => void save()}
	{onClose}
>
	{#if part === 'image'}
		<Image {id} bind:draft {images} disabled={saving} {problem} {touch} />
	{:else if part === 'environment'}
		<Environment {id} bind:draft disabled={saving} {problem} {touch} />
	{:else if part === 'command'}
		<Command {id} bind:draft disabled={saving} {problem} {touch} />
	{:else if part === 'network'}
		<Network
			{id}
			bind:draft
			networks={networks ?? []}
			{usedPorts}
			{hostAdmin}
			fixed={target.stack ? (target.network?.name ?? target.stack) : ''}
			disabled={saving}
			{problem}
			{touch}
		/>
	{:else if part === 'storage'}
		<Storage
			{id}
			bind:draft
			{datasets}
			{suggestions}
			{app}
			{hostAdmin}
			disabled={saving}
			{problem}
			{touch}
		/>
	{:else if part === 'restart'}
		<div class="grid gap-4 sm:grid-cols-2">
			<Restart {id} bind:draft disabled={saving} {problem} {touch} />
		</div>
	{:else if part === 'devfs'}
		<Devfs {id} bind:draft {hostAdmin} disabled={saving} {problem} {touch} />
	{:else}
		<Advanced {id} bind:draft {hostAdmin} disabled={saving} showDevfs={false} {problem} {touch} />
	{/if}
	<p class="text-muted-foreground text-xs leading-5">
		Saving recreates the container{live ? ' and restarts it' : ''}. Its volumes keep their data.
	</p>
</EditDialog>
