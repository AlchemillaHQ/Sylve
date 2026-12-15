<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { createTemplate, updateTemplate } from '$lib/api/utilities/cloud-init';
	import { Input } from '$lib/components/ui/input/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import type { CloudInitTemplate, CloudInitTemplateInput } from '$lib/types/utilities/cloud-init';
	import { isAPIResponse } from '$lib/utils/http';
	import { generateTemplate } from '$lib/utils/utilities/cloud-init';
	import { onDestroy, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import { technicalDetail } from '../../Datacenter/Backups/shared';
	import { typing } from '../../typing.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import {
		BLANK,
		copyName,
		EXAMPLES,
		PLACEHOLDERS,
		hasCode,
		nameIssue,
		templateReason,
		uniqueName,
		yamlProblem,
		type Mode
	} from './templates';

	type Field = 'name' | 'user' | 'meta' | 'networkConfig';
	type YAMLField = Exclude<Field, 'name'>;

	let {
		hostname,
		mode,
		templates,
		onClose,
		onSaved
	}: {
		hostname: string;
		mode: Mode;
		templates: CloudInitTemplate[];
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const host = untrack(() => hostname);
	const opened = untrack(() => mode);
	const others = untrack(() => templates);
	const source = opened.kind === 'new' ? null : opened.template;
	const editing = opened.kind === 'edit' ? opened.template : null;
	const initial: CloudInitTemplateInput = {
		name: editing ? editing.name : source ? copyName(source.name, others) : '',
		user: source?.user ?? '',
		meta: source?.meta ?? '',
		networkConfig: source?.networkConfig ?? ''
	};

	let draft = $state<CloudInitTemplateInput>({ ...initial });
	let example = $state(BLANK);
	let suggested = '';
	const touched = new SvelteSet<Field>();
	let attempted = $state(false);
	let saving = $state(false);
	let error = $state('');
	let detail = $state('');
	let rejected = $state<{ field: Field; message: string; reason: string; value: string } | null>(
		null
	);
	let closed = false;

	let issues = $derived<Record<Field, string>>({
		name: nameIssue(draft.name, others, editing?.id ?? null),
		user: draft.user.trim() ? '' : 'Required',
		meta: draft.meta.trim() ? '' : 'Required',
		networkConfig: ''
	});
	let invalid = $derived(Object.values(issues).some(Boolean));
	let changed = $derived(
		!editing ||
			draft.name.trim() !== initial.name ||
			draft.user !== initial.user ||
			draft.meta !== initial.meta ||
			draft.networkConfig !== initial.networkConfig
	);

	onDestroy(() => (closed = true));

	function standing(field: Field): boolean {
		return rejected?.field === field && rejected.value === draft[field];
	}

	function problem(field: Field): string {
		if (standing(field)) return rejected?.message ?? '';
		const issue = issues[field];
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return touched.has(field) && issue !== 'Required' ? issue : '';
	}

	function applyExample(value: string) {
		const sample =
			value === BLANK ? { user: '', meta: '', networkConfig: '' } : generateTemplate(value);
		example = value;
		draft.user = sample.user;
		draft.meta = sample.meta;
		draft.networkConfig = sample.networkConfig;
		if (draft.name.trim() && draft.name !== suggested) return;
		suggested =
			value === BLANK
				? ''
				: uniqueName(EXAMPLES.find((entry) => entry.value === value)?.label ?? value, others);
		draft.name = suggested;
	}

	async function submit() {
		attempted = true;
		if (saving || invalid || !changed) return;
		saving = true;
		error = '';
		detail = '';
		const payload: CloudInitTemplateInput = { ...draft, name: draft.name.trim() };
		const result = await (
			editing
				? updateTemplate(editing.id, payload, { hostname: host })
				: createTemplate(payload, { hostname: host })
		).catch(() => null);
		if (closed) return;
		saving = false;
		if (!result) {
			error = 'Sylve couldn’t be reached.';
			return;
		}
		if (isAPIResponse(result)) {
			const yaml = yamlProblem(result);
			if (yaml) {
				rejected = {
					field: yaml.field,
					message: yaml.line ? `Not valid YAML on line ${yaml.line}` : 'Not valid YAML',
					reason: yaml.problem,
					value: draft[yaml.field]
				};
				return;
			}
			if (hasCode(result, 'cloud_init_template_name_conflict')) {
				rejected = {
					field: 'name',
					message: 'Another template has this name',
					reason: '',
					value: draft.name
				};
				return;
			}
			error = templateReason(
				result,
				editing ? 'The changes couldn’t be saved.' : 'The template couldn’t be created.'
			);
			detail = technicalDetail(result);
			return;
		}
		toast.success(editing ? `Saved ${result.name}` : `Created ${result.name}`, {
			position: 'bottom-center'
		});
		onSaved();
		onClose();
	}
</script>

{#snippet yaml(key: YAMLField, label: string, help: string, height: string)}
	<FieldBlock id="{id}-{key}" {label} {help} error={problem(key)} class="flex flex-col">
		<Textarea
			id="{id}-{key}"
			value={draft[key]}
			placeholder={PLACEHOLDERS[key]}
			class="placeholder:text-muted-foreground/50 flex-1 font-mono text-sm {height}"
			spellcheck={false}
			disabled={saving}
			oninput={(event) => (draft[key] = event.currentTarget.value)}
			onblur={() => touched.add(key)}
			aria-invalid={problem(key) ? true : undefined}
			aria-describedby={problem(key) ? `${id}-${key}-error` : undefined}
		/>
		{#if standing(key) && rejected?.reason}
			<p class="text-muted-foreground text-xs break-words">{rejected.reason}</p>
		{/if}
	</FieldBlock>
{/snippet}

<EditDialog
	title={editing ? `Edit ${editing.name}` : source ? `Duplicate ${source.name}` : 'New Template'}
	icon={editing ? 'icon-[lucide--pencil]' : source ? 'icon-[lucide--copy]' : 'icon-[lucide--plus]'}
	description="The Cloud-Init data this template fills in for VMs."
	size="sm:max-w-2xl"
	{saving}
	changed={changed && !(attempted && invalid)}
	{error}
	{detail}
	action={editing ? 'Save Changes' : 'Create Template'}
	busy={editing ? 'Saving…' : 'Creating…'}
	onSubmit={() => void submit()}
	{onClose}
>
	<div class="grid gap-4 {opened.kind === 'new' ? 'sm:grid-cols-2' : ''}">
		<FieldBlock
			id="{id}-name"
			label="Name"
			help="Shown when you pick a template for a VM. Each name is used once on this node."
			error={problem('name')}
		>
			<Input
				id="{id}-name"
				value={draft.name}
				placeholder={PLACEHOLDERS.name}
				class="placeholder:text-muted-foreground/50"
				disabled={saving}
				oninput={(event) => (draft.name = event.currentTarget.value)}
				onblur={() => touched.add('name')}
				aria-invalid={problem('name') ? true : undefined}
				aria-describedby={problem('name') ? `${id}-name-error` : undefined}
			/>
		</FieldBlock>
		{#if opened.kind === 'new'}
			<FieldBlock
				id="{id}-example"
				label="Start From"
				help="Fills the fields below from an example, and Blank empties them again. Replace placeholders such as YOUR_GITHUB_USERNAME before using an example."
			>
				<Select.Root type="single" value={example} onValueChange={applyExample} disabled={saving}>
					<Select.Trigger id="{id}-example" class="bg-background dark:hover:bg-input/30 w-full">
						<span class="truncate"
							>{EXAMPLES.find((entry) => entry.value === example)?.label ?? 'Blank'}</span
						>
					</Select.Trigger>
					<Select.Content class="z-60">
						{#each EXAMPLES as entry (entry.value)}
							<Select.Item value={entry.value} label={entry.label} />
						{/each}
					</Select.Content>
				</Select.Root>
			</FieldBlock>
		{/if}
	</div>
	{@render yaml(
		'user',
		'User Data',
		'The #cloud-config YAML: users, keys, packages and commands.',
		'min-h-52'
	)}
	<div class="grid gap-4 sm:grid-cols-2">
		{@render yaml('meta', 'Meta Data', 'The instance ID and hostname, as YAML.', 'min-h-40')}
		{@render yaml(
			'networkConfig',
			'Network Config',
			'Optional network configuration as YAML. Leave it empty for DHCP.',
			'min-h-40'
		)}
	</div>
</EditDialog>
