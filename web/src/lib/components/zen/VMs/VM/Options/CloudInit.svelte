<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { getTemplates } from '$lib/api/utilities/cloud-init';
	import { modifyCloudInitData } from '$lib/api/vm/vm';
	import * as Select from '$lib/components/ui/select/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import type { CloudInitTemplate } from '$lib/types/utilities/cloud-init';
	import type { VM } from '$lib/types/vm/vm';
	import { asResult } from '$lib/utils/http';
	import { onDestroy, onMount, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import FieldBlock from '../../Create/Field.svelte';
	import Toggle from '../../Create/Toggle.svelte';
	import EditDialog from '../EditDialog.svelte';
	import { hasCloudInit, optionProblem, type Field } from './options';
	import { typing } from '../../../typing.svelte';

	let {
		hostname,
		vm,
		onClose,
		onSaved
	}: { hostname: string; vm: VM; onClose: () => void; onSaved: () => void } = $props();

	type Key = 'userData' | 'metaData' | 'networkConfig';

	const id = $props.id();
	const owner = untrack(() => vm);
	const lifetime = new AbortController();
	const fallback = 'Cloud-Init couldn’t be saved.';

	let enabled = $state(hasCloudInit(owner));
	const saved = {
		data: owner.cloudInitData ?? '',
		meta: owner.cloudInitMetaData ?? '',
		network: owner.cloudInitNetworkConfig ?? ''
	};

	let draft = $state<Record<Key, string>>({
		userData: saved.data,
		metaData: saved.meta,
		networkConfig: saved.network
	});
	let templates = $state.raw<CloudInitTemplate[]>([]);
	let chosen = $state('');
	const touched = new SvelteSet<Key>();
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let rejected = $state<{ field: Field; message: string; value: string } | null>(null);

	onDestroy(() => lifetime.abort());

	onMount(() => {
		void asResult(getTemplates({ hostname, signal: lifetime.signal })).then((result) => {
			if (!lifetime.signal.aborted && Array.isArray(result)) templates = result;
		});
	});

	let next = $derived(
		enabled
			? { data: draft.userData, meta: draft.metaData, network: draft.networkConfig }
			: { data: '', meta: '', network: '' }
	);
	let changed = $derived(
		enabled !== hasCloudInit(owner) ||
			next.data !== saved.data ||
			next.meta !== saved.meta ||
			next.network !== saved.network
	);
	let issues = $derived.by(() => {
		const found: Partial<Record<Key, string>> = {};
		if (!enabled) return found;
		if (!draft.userData.trim()) found.userData = 'Required';
		if (!draft.metaData.trim()) found.metaData = 'Required';
		return found;
	});

	function problem(field: Key): string {
		if (rejected?.field === field && rejected.value === draft[field]) return rejected.message;
		const issue = issues[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return touched.has(field) && issue !== 'Required' ? issue : '';
	}

	function applyTemplate(value: string) {
		const template = templates.find((entry) => String(entry.id) === value);
		if (!template) return;
		chosen = value;
		draft.userData = template.user;
		draft.metaData = template.meta;
		draft.networkConfig = template.networkConfig;
	}

	async function submit() {
		attempted = true;
		if (saving || Object.keys(issues).length > 0 || !changed) return;
		saving = true;
		saveError = '';
		try {
			const response = await modifyCloudInitData(owner.rid, next.data, next.meta, next.network, {
				hostname,
				signal: lifetime.signal
			});
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				toast.success(
					enabled
						? `Cloud-Init saved for ${owner.name}`
						: `Cloud-Init turned off for ${owner.name}`,
					{ position: 'bottom-center' }
				);
				onSaved();
				onClose();
				return;
			}
			const found = optionProblem(response, fallback);
			if (found.field === 'networkConfig') {
				rejected = { field: found.field, message: found.message, value: draft.networkConfig };
			} else {
				saveError = found.message;
			}
		} catch {
			if (!lifetime.signal.aborted) saveError = fallback;
		} finally {
			if (!lifetime.signal.aborted) saving = false;
		}
	}
</script>

{#snippet yaml(key: Key, label: string, placeholder: string, help: string, rows: number)}
	<FieldBlock id="{id}-{key}" {label} {help} error={problem(key)} class="flex flex-col">
		<Textarea
			id="{id}-{key}"
			value={draft[key]}
			{rows}
			{placeholder}
			class="flex-1 font-mono text-sm"
			spellcheck={false}
			disabled={saving}
			oninput={(event) => (draft[key] = event.currentTarget.value)}
			onblur={() => touched.add(key)}
			aria-invalid={problem(key) ? true : undefined}
			aria-describedby={problem(key) ? `${id}-${key}-error` : undefined}
		/>
	</FieldBlock>
{/snippet}

<EditDialog
	title="Cloud-Init — {owner.name}"
	icon="icon-[lucide--cloud-cog]"
	description="The Cloud-Init data {owner.name} reads on boot."
	size="sm:max-w-2xl"
	{saving}
	{changed}
	error={saveError}
	onSubmit={() => void submit()}
	{onClose}
>
	<div class="grid gap-2 sm:grid-cols-2">
		<Toggle
			id="{id}-enabled"
			label="Cloud-Init"
			help="Sets up the guest from a cloud image: users, keys, hostname and network. Turning it off removes the data."
			checked={enabled}
			disabled={saving}
			onChange={(value) => (enabled = value)}
		/>
		<Select.Root
			type="single"
			value={chosen}
			onValueChange={applyTemplate}
			disabled={saving || !enabled || !templates.length}
		>
			<Select.Trigger
				class="bg-background dark:hover:bg-input/30 h-auto min-h-9 w-full"
				aria-label="Fill From a Template"
				title={!enabled
					? 'Turn on Cloud-Init first'
					: templates.length
						? undefined
						: 'Make templates in Tools › Cloud Init Templates'}
			>
				{@const template = templates.find((entry) => String(entry.id) === chosen)}
				{#if template}
					<span class="truncate">{template.name}</span>
				{:else}
					<span class="text-muted-foreground"
						>{templates.length ? 'Fill From a Template' : 'No Templates on This Node'}</span
					>
				{/if}
			</Select.Trigger>
			<Select.Content class="max-h-72">
				{#each templates as template (template.id)}
					<Select.Item value={String(template.id)} label={template.name} />
				{/each}
			</Select.Content>
		</Select.Root>
	</div>
	{#if enabled}
		{@render yaml(
			'userData',
			'User Data',
			'YAML Starting With #cloud-config',
			'The #cloud-config YAML: users, keys, packages and commands.',
			8
		)}
		<div class="grid gap-4 sm:grid-cols-2">
			{@render yaml(
				'metaData',
				'Meta Data',
				'YAML With instance-id',
				'The instance ID and hostname, as YAML.',
				5
			)}
			{@render yaml(
				'networkConfig',
				'Network Config',
				'Optional',
				'Optional network configuration as YAML. Leave it empty for DHCP.',
				5
			)}
		</div>
	{/if}
</EditDialog>
