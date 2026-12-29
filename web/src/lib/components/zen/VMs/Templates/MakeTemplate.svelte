<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { captureVMTemplate, getSimpleVMTemplates } from '$lib/api/vm/vm';
	import { Input } from '$lib/components/ui/input/index.js';
	import { allowed } from '$lib/stores/permissions.svelte';
	import type { VM } from '$lib/types/vm/vm';
	import { isAPIResponse } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { technicalDetail } from '../../Datacenter/Backups/shared';
	import Picker from '../../Datacenter/Permissions/Picker.svelte';
	import { typing } from '../../typing.svelte';
	import FieldBlock from '../Create/Field.svelte';
	import EditDialog from '../VM/EditDialog.svelte';
	import { templateTasks } from './tasks.svelte';
	import { captureBlock, captureError } from './templates';

	let {
		hostname,
		vms,
		vm: fixed,
		onClose
	}: {
		hostname: string;
		vms: VM[];
		vm?: VM;
		onClose: () => void;
	} = $props();

	const id = $props.id();
	const start = untrack(() => fixed);
	let chosen = $state(start ? String(start.rid) : '');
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

	getSimpleVMTemplates(untrack(() => hostname))
		.then((list) => {
			if (!closed) names = list.map((entry) => entry.name);
		})
		.catch(() => {
			if (!closed) names = [];
		});

	let pending = $derived(templateTasks.on(hostname));
	let vm = $derived(vms.find((entry) => String(entry.rid) === chosen) ?? null);
	let options = $derived(
		[...vms]
			.sort((a, b) => a.rid - b.rid)
			.map((entry) => ({
				value: String(entry.rid),
				label: entry.name,
				detail: `VM ${entry.rid}`,
				icon: 'icon-[material-symbols--monitor-outline]',
				reason: captureBlock(entry, allowed('Guest.Allocate', `/vm/${entry.rid}`), pending)
			}))
	);
	let issues = $derived({
		vm: vm ? captureBlock(vm, allowed('Guest.Allocate', `/vm/${vm.rid}`), pending) : 'Required',
		name: nameIssue()
	});
	let invalid = $derived(Object.values(issues).some(Boolean));

	function nameIssue(): string {
		const value = name.trim();
		if (!value) return 'Required';
		if (new TextEncoder().encode(value).length > 120) return 'Use at most 120 bytes';
		const lower = value.toLowerCase();
		if (names?.some((entry) => entry.toLowerCase() === lower)) {
			return 'Another template has this name';
		}
		return '';
	}

	function shown(field: keyof typeof issues): string {
		const issue = issues[field];
		if (field === 'name' && (typing(`${id}-name`) || (!attempted && !touched))) return '';
		return attempted || issue !== 'Required' ? issue : '';
	}

	async function submit() {
		attempted = true;
		if (saving || invalid || !vm) return;
		const source = vm;
		const label = name.trim();
		saving = true;
		saveError = '';
		saveDetail = '';
		try {
			const result = await captureVMTemplate(source.rid, { name: label }, hostname);
			if (closed) return;
			if (isAPIResponse(result)) {
				saveError = captureError(result, 'The template couldn’t be made.');
				saveDetail = technicalDetail(result);
				return;
			}
			templateTasks.add({
				id: result.taskId,
				hostname,
				kind: 'capture',
				name: label,
				guestId: source.rid,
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
	icon="icon-[mdi--monitor-shimmer]"
	description="Copy a shut-off VM’s disks and settings into a template. The VM itself isn’t changed."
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
			id="{id}-vm"
			label="VM"
			help="The VM to copy. It has to be shut off, and it stays exactly as it is."
			error={shown('vm')}
		>
			<Picker
				id="{id}-vm"
				value={chosen}
				{options}
				placeholder="Choose a VM"
				search="Search VMs…"
				empty="No VMs match."
				disabled={saving}
				invalid={Boolean(shown('vm'))}
				describedBy={shown('vm') ? `${id}-vm-error` : undefined}
				onChange={(value) => {
					chosen = value;
					const picked = vms.find((entry) => String(entry.rid) === value);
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
