<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { updateNotificationRule } from '$lib/api/notifications';
	import { Input } from '$lib/components/ui/input/index.js';
	import type {
		NotificationRule,
		NotificationRulesConfig,
		NotificationRuleTemplate
	} from '$lib/types/notifications';
	import { isAPIResponse } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { typing } from '../../typing.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import { configNumbers, problemOf, THRESHOLDS, updateOf } from './notifications';

	let {
		rule,
		template,
		onClose,
		onSaved
	}: {
		rule: NotificationRule;
		template?: NotificationRuleTemplate;
		onClose: () => void;
		onSaved: (config: NotificationRulesConfig) => void;
	} = $props();

	const id = $props.id();
	const original = untrack(() => rule);
	const spec = THRESHOLDS[original.templateKey];
	const saved = configNumbers(
		original.config,
		untrack(() => template?.defaultConfig ?? '')
	);

	let warning = $state(String(saved[spec.warning] ?? ''));
	let critical = $state(String(saved[spec.critical] ?? ''));
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let saveDetail = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	function parse(value: string): number | null {
		const text = value.trim();
		if (!/^\d+(\.\d+)?$/.test(text)) return null;
		return Number(text);
	}

	let issues = $derived.by(() => {
		const low = parse(warning);
		const high = parse(critical);
		return {
			warning: low === null ? (warning.trim() ? 'A number from 0' : 'Required') : '',
			critical:
				high === null
					? critical.trim()
						? 'A number'
						: 'Required'
					: high > spec.max
						? `At most ${spec.max}${spec.unit === '%' ? '%' : ` ${spec.unit}`}`
						: low !== null && high <= low
							? 'Above the warning'
							: ''
		};
	});
	let valid = $derived(!issues.warning && !issues.critical);
	let changed = $derived(
		parse(warning) !== (saved[spec.warning] ?? null) ||
			parse(critical) !== (saved[spec.critical] ?? null)
	);

	function problem(field: 'warning' | 'critical'): string {
		if (typing(`${id}-${field}`)) return '';
		return attempted || issues[field] !== 'Required' ? issues[field] : '';
	}

	async function submit() {
		attempted = true;
		if (saving || !valid) return;
		if (!changed) {
			onClose();
			return;
		}
		saving = true;
		saveError = '';
		saveDetail = '';
		try {
			const next = {
				...configNumbers(original.config, ''),
				[spec.warning]: parse(warning),
				[spec.critical]: parse(critical)
			};
			const response = await updateNotificationRule(
				original.id,
				updateOf(original, { config: JSON.stringify(next) })
			);
			if (closed) return;
			if (isAPIResponse(response)) {
				const found = problemOf(response, 'The thresholds couldn’t be saved.');
				saveError = found.message;
				saveDetail = found.detail;
				return;
			}
			toast.success(`Saved the ${spec.label} thresholds for ${original.targetLabel}`, {
				position: 'bottom-center'
			});
			onSaved(response);
			onClose();
		} catch {
			if (!closed) saveError = 'The thresholds couldn’t be saved.';
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

{#snippet number(field: 'warning' | 'critical', label: string, help: string, value: string)}
	<FieldBlock id="{id}-{field}" {label} {help} error={problem(field)}>
		<div class="relative">
			<Input
				id="{id}-{field}"
				{value}
				inputmode="decimal"
				autocomplete="off"
				class="pr-10 font-mono"
				disabled={saving}
				oninput={(event) => {
					if (field === 'warning') warning = event.currentTarget.value;
					else critical = event.currentTarget.value;
				}}
				aria-invalid={problem(field) ? true : undefined}
			/>
			<span
				class="text-muted-foreground pointer-events-none absolute inset-y-0 right-3 flex items-center text-sm"
				aria-hidden="true"
			>
				{spec.unit}
			</span>
		</div>
	</FieldBlock>
{/snippet}

<EditDialog
	title="Thresholds for {original.targetLabel}"
	icon="icon-[lucide--gauge]"
	description="When Sylve warns about this disk’s {spec.label}."
	{saving}
	changed={!(attempted && !valid)}
	error={saveError}
	detail={saveDetail}
	onSubmit={() => void submit()}
	{onClose}
>
	<div class="grid gap-4 sm:grid-cols-2">
		{@render number(
			'warning',
			'Warning',
			`Send a warning once the ${spec.label} reaches this.`,
			warning
		)}
		{@render number(
			'critical',
			'Critical',
			`Send a critical alert once the ${spec.label} reaches this. It has to be above the warning.`,
			critical
		)}
	</div>
</EditDialog>
