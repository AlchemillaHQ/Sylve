<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { convertJailToTemplate, getSimpleJailTemplates } from '$lib/api/jail/jail';
	import { Input } from '$lib/components/ui/input/index.js';
	import { allowed } from '$lib/stores/permissions.svelte';
	import type { Jail } from '$lib/types/jail/jail';
	import { isAPIResponse } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { technicalDetail } from '../../Datacenter/Backups/shared';
	import Picker from '../../Datacenter/Permissions/Picker.svelte';
	import { typing } from '../../typing.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import type { Live } from '../jails';
	import { jailTemplateTasks } from './tasks.svelte';
	import { captureBlock, captureError } from './templates';

	let {
		hostname,
		jails,
		states,
		jail: fixed,
		onClose
	}: {
		hostname: string;
		jails: Jail[];
		states: Map<number, Live>;
		jail?: Jail;
		onClose: () => void;
	} = $props();

	const id = $props.id();
	const start = untrack(() => fixed);
	let chosen = $state(start ? String(start.ctId) : '');
	let name = $state(start ? `${start.name} Template` : '');
	let named = $state(false);
	let names = $state.raw<string[] | null>(null);
	let touched = $state(false);
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let saveDetail = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	getSimpleJailTemplates(untrack(() => hostname))
		.then((list) => {
			if (!closed) names = list.map((entry) => entry.name);
		})
		.catch(() => {
			if (!closed) names = [];
		});

	let pending = $derived(jailTemplateTasks.on(hostname));
	let jail = $derived(jails.find((entry) => String(entry.ctId) === chosen) ?? null);

	function blockOf(entry: Jail): string {
		return captureBlock(
			entry,
			states.get(entry.ctId),
			allowed('Guest.Allocate', `/jail/${entry.ctId}`),
			pending
		);
	}

	let options = $derived(
		[...jails]
			.sort((a, b) => a.ctId - b.ctId)
			.map((entry) => ({
				value: String(entry.ctId),
				label: entry.name,
				detail: `Jail ${entry.ctId}`,
				icon: 'icon-[hugeicons--prison]',
				reason: blockOf(entry)
			}))
	);
	let issues = $derived({
		jail: jail ? blockOf(jail) : 'Required',
		name: nameIssue()
	});
	let invalid = $derived(Object.values(issues).some(Boolean));

	function nameIssue(): string {
		const value = name.trim();
		if (!value) return 'Required';
		if (value.length > 120) return 'Use at most 120 characters';
		if (names?.includes(value)) return 'Another template has this name';
		return '';
	}

	function shown(field: keyof typeof issues): string {
		const issue = issues[field];
		if (field === 'name' && (typing(`${id}-name`) || (!attempted && !touched))) return '';
		return attempted || issue !== 'Required' ? issue : '';
	}

	async function submit() {
		attempted = true;
		if (saving || invalid || !jail) return;
		const source = jail;
		const label = name.trim();
		saving = true;
		saveError = '';
		saveDetail = '';
		try {
			const result = await convertJailToTemplate(source.ctId, { name: label }, hostname);
			if (closed) return;
			if (isAPIResponse(result)) {
				saveError = captureError(result, 'The template couldn’t be made.');
				saveDetail = technicalDetail(result);
				return;
			}
			jailTemplateTasks.add({
				id: result.taskId,
				hostname,
				kind: 'capture',
				name: label,
				guestId: source.ctId,
				count: 1,
				first: ''
			});
			toast.success(`Making “${label}” from ${source.name}…`, { position: 'bottom-center' });
			onClose();
		} catch {
			if (!closed) saveError = 'The template couldn’t be made.';
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title={start ? `Make a Template from ${start.name}` : 'New Template'}
	icon="icon-[lucide--layout-template]"
	description="Copy a stopped jail’s files and settings into a template. The jail itself isn’t changed."
	action="Make Template"
	busy="Starting…"
	{saving}
	changed
	error={saveError}
	detail={saveDetail}
	onSubmit={() => void submit()}
	{onClose}
>
	{#if !start}
		<FieldBlock
			id="{id}-jail"
			label="Jail"
			help="The jail to copy. It has to be stopped, and it stays exactly as it is."
			error={shown('jail')}
		>
			<Picker
				id="{id}-jail"
				value={chosen}
				{options}
				placeholder="Choose a Jail"
				search="Search jails…"
				empty="No jails match."
				disabled={saving}
				invalid={Boolean(shown('jail'))}
				describedBy={shown('jail') ? `${id}-jail-error` : undefined}
				onChange={(value) => {
					chosen = value;
					const picked = jails.find((entry) => String(entry.ctId) === value);
					if (picked && !named) name = `${picked.name} Template`;
				}}
			/>
		</FieldBlock>
	{/if}
	<FieldBlock
		id="{id}-name"
		label="Name"
		help="Templates on this node need different names."
		error={shown('name')}
	>
		<Input
			id="{id}-name"
			value={name}
			placeholder="Template Name"
			autocomplete="off"
			disabled={saving}
			oninput={(event) => {
				name = event.currentTarget.value;
				named = true;
			}}
			onblur={() => (touched = true)}
			aria-invalid={shown('name') ? true : undefined}
			aria-describedby={shown('name') ? `${id}-name-error` : undefined}
		/>
	</FieldBlock>
</EditDialog>
