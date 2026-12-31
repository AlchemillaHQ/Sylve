<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { setPackageMonitoring } from '$lib/api/jail/packages';
	import { Input } from '$lib/components/ui/input/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import { packageReason, type PackageMonitoring } from '$lib/types/jail/packages';
	import { isAPIResponse } from '$lib/utils/http';
	import { cronToHuman } from '$lib/utils/time';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { cronIssue } from '../../../Datacenter/Backups/Jobs/jobs.svelte';
	import { typing } from '../../../typing.svelte';
	import FieldBlock from '../../../VMs/Create/Field.svelte';
	import EditDialog from '../../../VMs/VM/EditDialog.svelte';
	import { CUSTOM, NEVER, SCHEDULES, scheduleOf } from './packages';

	let {
		hostname,
		ctId,
		name,
		monitoring,
		onClose,
		onSaved
	}: {
		hostname: string;
		ctId: number;
		name: string;
		monitoring: PackageMonitoring;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const original = untrack(() => monitoring);
	const startFrequency = scheduleOf(original);
	const startCron = original.cronExpr || '0 3 * * *';

	let frequency = $state(startFrequency);
	let cron = $state(startCron);
	let touched = $state(false);
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let rejected = $state<{ message: string; value: string } | null>(null);
	let closed = false;

	onDestroy(() => (closed = true));

	let issue = $derived(frequency === CUSTOM ? cronIssue(cron) : '');
	let cronText = $derived(frequency === CUSTOM && !issue ? cronToHuman(cron.trim()) : '');
	let changed = $derived(
		frequency !== startFrequency || (frequency === CUSTOM && cron.trim() !== original.cronExpr)
	);

	function problem(): string {
		if (rejected?.value === cron) return rejected.message;
		if (typing(`${id}-cron`)) return '';
		if (attempted) return issue;
		return touched && issue !== 'Required' ? issue : '';
	}

	async function submit() {
		attempted = true;
		if (saving || issue || !changed) return;
		saving = true;
		saveError = '';
		const enabled = frequency !== NEVER;
		const custom = frequency === CUSTOM;
		try {
			const result = await setPackageMonitoring(
				ctId,
				enabled,
				!enabled || custom ? original.intervalHours : Number(frequency),
				!enabled ? original.cronExpr : custom ? cron.trim() : '',
				{ hostname }
			);
			if (closed) return;
			if (isAPIResponse(result)) {
				const message = packageReason(result.message, 'The schedule couldn’t be saved.');
				if (result.message?.startsWith('invalid_package_audit_cron')) {
					rejected = { message: 'Not a valid cron expression', value: cron };
				} else {
					saveError = message;
				}
				return;
			}
			toast.success(
				enabled ? `Scheduled audits saved for ${name}` : `Scheduled audits turned off for ${name}`,
				{ position: 'bottom-center' }
			);
			onSaved();
			onClose();
		} catch {
			if (!closed) saveError = 'The schedule couldn’t be saved.';
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title="Scheduled Audit — {name}"
	icon="icon-[lucide--calendar-clock]"
	description="How often Sylve checks the jail’s packages for known vulnerabilities."
	{saving}
	{changed}
	error={saveError}
	onSubmit={() => void submit()}
	{onClose}
>
	<div class="grid gap-4 {frequency === CUSTOM ? 'sm:grid-cols-2' : ''}">
		<FieldBlock
			id="{id}-frequency"
			label="How Often"
			help="Sylve audits the jail’s packages on this schedule and notifies you when it finds vulnerabilities. Use Custom (Cron) for anything else."
		>
			<Select.Root
				type="single"
				value={frequency}
				onValueChange={(value) => (frequency = value)}
				disabled={saving}
			>
				<Select.Trigger id="{id}-frequency" class="bg-background w-full dark:hover:bg-input/30">
					<span class="truncate">
						{SCHEDULES.find((entry) => entry.value === frequency)?.label ?? 'Custom (Cron)'}
					</span>
				</Select.Trigger>
				<Select.Content class="z-60">
					{#each SCHEDULES as entry (entry.value)}
						<Select.Item value={entry.value} label={entry.label} />
					{/each}
					<Select.Item value={CUSTOM} label="Custom (Cron)" />
				</Select.Content>
			</Select.Root>
		</FieldBlock>
		{#if frequency === CUSTOM}
			{@const error = problem()}
			<FieldBlock
				id="{id}-cron"
				label="Cron Expression"
				help="Five fields: minute, hour, day of month, month and day of week."
				{error}
			>
				<div class="relative" title={cronText && !error ? cronText : undefined}>
					<Input
						id="{id}-cron"
						value={cron}
						placeholder="Cron Expression"
						class="font-mono"
						autocomplete="off"
						spellcheck={false}
						disabled={saving}
						oninput={(event) => (cron = event.currentTarget.value)}
						onblur={() => (touched = true)}
						aria-invalid={error ? true : undefined}
						aria-describedby={error ? `${id}-cron-error` : cronText ? `${id}-cron-text` : undefined}
					/>
					{#if cronText && !error}
						<span
							id="{id}-cron-text"
							class="text-muted-foreground pointer-events-none absolute inset-y-0 right-3 flex items-center font-mono text-sm"
							style="max-width: calc(100% - {cron.length + 4}ch)"
						>
							<span class="truncate font-sans text-xs">{cronText}</span>
						</span>
					{/if}
				</div>
			</FieldBlock>
		{/if}
	</div>
</EditDialog>
