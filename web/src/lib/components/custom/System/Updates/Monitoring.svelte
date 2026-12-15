<script lang="ts">
	import { setHostUpdateMonitoring } from '$lib/api/system/updates';
	import SpanWithIcon from '$lib/components/custom/SpanWithIcon.svelte';
	import Button from '$lib/components/ui/button/button.svelte';
	import Combobox from '$lib/components/ui/custom-input/combobox.svelte';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import {
		hostUpdateReason,
		hostUpdateSuperuserOnly,
		type HostUpdates
	} from '$lib/types/system/updates';
	import { isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { convertDbTime, cronToHuman } from '$lib/utils/time';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';

	let {
		open = $bindable(),
		node,
		view,
		enabled,
		afterChange
	}: {
		open: boolean;
		node: string;
		view: HostUpdates;
		enabled: boolean;
		afterChange: () => Promise<void>;
	} = $props();
	let frequency = $state(
		untrack(() => (view.monitoring ? view.cronExpr || String(view.intervalHours) : 'never'))
	);
	let frequencyOpen = $state(false);
	const presets = [
		{ label: 'Never', value: 'never' },
		{ label: 'Every 6 hours', value: '6' },
		{ label: 'Every 12 hours', value: '12' },
		{ label: 'Daily', value: '24' }
	];
	const customCron = $derived(!presets.some((preset) => preset.value === frequency));
	const cronDescription = $derived(customCron ? cronToHuman(frequency.trim()) : '');
	const invalidFrequency = $derived(
		customCron &&
			(frequency.length > 256 || frequency.trim().split(/\s+/).length !== 5 || !cronDescription)
	);
	let saving = $state(false);
	const controller = new AbortController();
	onDestroy(() => controller.abort());
	const date = (value: string | null) => (value ? convertDbTime(value) : 'Never');
	async function save() {
		if (saving || !enabled || invalidFrequency) return;
		saving = true;
		try {
			const result = await setHostUpdateMonitoring(
				frequency !== 'never',
				frequency === 'never' || customCron ? view.intervalHours : Number(frequency),
				frequency === 'never' ? view.cronExpr : customCron ? frequency.trim() : '',
				{ hostname: node, signal: controller.signal }
			);
			if (controller.signal.aborted) return;
			if (isAPIResponse(result)) {
				toast.error(hostUpdateReason(result.message), { position: 'bottom-center' });
				return;
			}
			toast.success('Monitoring saved', { position: 'bottom-center' });
			void afterChange();
			open = false;
		} catch (cause) {
			if (!isRequestCancellation(cause)) throw cause;
		} finally {
			saving = false;
		}
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content
		class="flex max-h-[85vh] flex-col gap-0 overflow-hidden p-0 sm:max-w-md"
		controlsClass="top-5"
	>
		<Dialog.Header class="border-b px-6 py-5 pr-12 text-left">
			<Dialog.Title
				><SpanWithIcon
					icon="icon-[mdi--clock-outline]"
					size="h-5 w-5"
					gap="gap-2"
					title="Monitoring"
				/></Dialog.Title
			>
			<Dialog.Description>Checks for updates and known package vulnerabilities.</Dialog.Description>
		</Dialog.Header>
		<div class="min-h-0 space-y-5 overflow-y-auto px-6 py-5 text-sm">
			<div class="space-y-4">
				<Combobox
					label="Frequency"
					bind:open={frequencyOpen}
					bind:value={frequency}
					data={presets}
					placeholder="Select or enter a cron expression"
					hint="Custom cron uses the node's local time: minute hour day month weekday (0–6, Sunday = 0)."
					allowCustom={true}
					disallowEmpty={true}
					width="w-full"
					disabled={saving}
				/>
				{#if customCron}<p
						class="text-xs"
						class:text-destructive={invalidFrequency}
						role={invalidFrequency ? 'alert' : 'status'}
					>
						{invalidFrequency
							? 'Enter a valid five-field cron expression.'
							: `${cronDescription} (node local time)`}
					</p>{/if}
				<p class="text-muted-foreground text-xs leading-relaxed">
					Updates are never installed automatically. Delivery is configured under System →
					Notifications.
				</p>
			</div>
			<section class="space-y-3 border-t pt-5">
				<h3 class="font-medium">Recent activity</h3>
				<dl class="grid grid-cols-[auto_1fr] gap-x-6 gap-y-2 text-xs">
					<dt class="text-muted-foreground">Last package check</dt>
					<dd class="text-right">{date(view.checkedAt)}</dd>
					<dt class="text-muted-foreground">Last audit</dt>
					<dd class="text-right">{date(view.auditAt)}</dd>
					<dt class="text-muted-foreground">Last attempt</dt>
					<dd class="text-right">{date(view.lastAttemptAt)}</dd>
					<dt class="text-muted-foreground">Next check</dt>
					<dd class="text-right">{view.monitoring ? date(view.nextCheckAt) : 'Not scheduled'}</dd>
					{#if view.failureCount > 0}<dt class="text-muted-foreground">Failed checks in a row</dt>
						<dd class="text-right">{view.failureCount}</dd>{/if}
					{#if view.auditFailureCount > 0}<dt class="text-muted-foreground">
							Failed audits in a row
						</dt>
						<dd class="text-right">{view.auditFailureCount}</dd>{/if}
				</dl>
				{#if view.checkError}<p class="text-destructive text-xs">
						Check: {hostUpdateReason(view.checkError)}
					</p>{/if}
				{#if view.auditError}<p class="text-destructive text-xs">
						Audit: {hostUpdateReason(view.auditError)}
					</p>{/if}
			</section>
		</div>
		<Dialog.Footer class="border-t px-6 py-4"
			><Button
				onclick={save}
				disabled={saving || !enabled || invalidFrequency}
				title={enabled ? undefined : hostUpdateSuperuserOnly}
				>{saving ? 'Saving...' : 'Save'}</Button
			></Dialog.Footer
		>
	</Dialog.Content>
</Dialog.Root>
