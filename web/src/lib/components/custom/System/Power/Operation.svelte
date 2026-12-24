<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import SpanWithIcon from '$lib/components/custom/SpanWithIcon.svelte';
	import Button from '$lib/components/ui/button/button.svelte';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import {
		canManagePower,
		closePowerOperation,
		powerActionIcon,
		powerGuestHref,
		powerGuestState,
		powerGuestStatusText,
		powerGuestTypeLabel,
		powerOperationLabel,
		powerPhaseLabel,
		powerReason,
		powerSourceLabel,
		powerStartError,
		powerSteps,
		powerWaitingText,
		type PowerGuestState,
		type PowerStepState,
		usePowerOperation
	} from '$lib/stores/power.svelte';
	import { convertDbTime } from '$lib/utils/time';
	import Pending from './Pending.svelte';
	import { untrack } from 'svelte';

	let { node, id }: { node: string; id: number } = $props();

	const { watch, reveal } = usePowerOperation(
		untrack(() => node),
		untrack(() => id)
	);
	let confirmingForce = $state(false);

	const op = $derived(watch.op);
	const canManage = $derived(canManagePower(node));
	const denied = 'You don’t have permission to power this node off.';
	const steps = $derived(op ? powerSteps(op) : []);
	const counts = $derived(watch.counts);
	const failed = $derived(
		watch.unavailable || op?.status === 'failed' || op?.status === 'interrupted'
	);

	const STEP_ICONS: Record<PowerStepState, string> = {
		done: 'icon-[mdi--check-circle-outline] text-green-600 dark:text-green-400',
		current: 'icon-[mdi--loading] animate-spin',
		attention: 'icon-[mdi--alert-circle-outline] text-amber-500',
		pending: 'icon-[mdi--circle-outline] text-muted-foreground',
		failed: 'icon-[mdi--close-circle-outline] text-destructive',
		stopped: 'icon-[mdi--cancel] text-muted-foreground'
	};
	const GUEST_TONES: Record<PowerGuestState, string> = {
		waiting: 'text-muted-foreground',
		stopping: '',
		stopped: 'text-green-600 dark:text-green-400',
		forced: 'text-amber-600 dark:text-amber-400',
		already: 'text-muted-foreground',
		moving: '',
		handed_off: 'text-green-600 dark:text-green-400',
		migrated: 'text-green-600 dark:text-green-400',
		failed: 'text-destructive',
		skipped: 'text-muted-foreground'
	};
	const note = $derived.by(() => {
		if (!op) return '';
		if (watch.unreachable && watch.hostGoingDown && op.action === 'reboot') {
			return op.maintenance && !op.exitAfterBoot
				? `This view picks up again when ${node} answers. It stays in maintenance until you exit it.`
				: `This view picks up again when ${node} answers. Guests set to start at boot start then.`;
		}
		if (!watch.active && watch.movable.length) {
			return watch.inMaintenance
				? 'Nothing starts here until you exit maintenance. After that, Move back brings the guests that were moved to other nodes back here.'
				: 'Move back brings the guests that were moved to other nodes back here, one at a time.';
		}
		if (op.action === 'maintenance' && op.status === 'success' && watch.inMaintenance) {
			return 'Nothing starts here until you exit maintenance.';
		}
		if (watch.showStart) {
			return op.action === 'reboot' && op.status === 'success'
				? 'Guests set to start at boot were started again. Start Guests starts the others that were running before.'
				: 'Start Guests starts every guest that was running before, in startup order. Guests already running are left alone.';
		}
		return '';
	});
	const headline = $derived.by(() => {
		if (!op) {
			if (watch.unavailable) return 'Operation unavailable';
			return 'Couldn’t load the operation. Retrying…';
		}
		if (watch.unreachable && watch.hostGoingDown) {
			if (op.action === 'reboot') return `Waiting for ${node} to come back…`;
			if (op.action === 'poweroff') return 'Powered off';
			return 'Shutting down';
		}
		if (watch.unreachable) return 'Connection lost. Reconnecting…';
		if (op.status === 'needs_attention') return 'Waiting for your decision';
		if (watch.active) {
			const progress = counts ? ` (${counts.done}/${counts.total})` : '';
			return `${powerPhaseLabel(op)}${progress}…`;
		}
		switch (op.status) {
			case 'success':
				if (op.action === 'reboot') return 'Rebooted';
				if (op.action === 'drain') return 'All guests stopped';
				if (op.action === 'maintenance')
					return watch.inMaintenance ? 'In maintenance' : 'Out of maintenance';
				return 'Powered off and started again';
			case 'cancelled':
				return 'Cancelled';
			case 'interrupted':
				return 'Interrupted';
			default:
				return 'Failed';
		}
	});
	const icon = $derived(
		watch.active || (!op && !watch.unavailable)
			? watch.unreachable && op?.action === 'poweroff'
				? 'icon-[mdi--power-plug-off-outline]'
				: op?.status === 'needs_attention'
					? 'icon-[mdi--alert-circle-outline] text-amber-500'
					: 'icon-[mdi--loading] animate-spin'
			: failed
				? 'icon-[mdi--alert-circle-outline]'
				: op?.status === 'cancelled'
					? 'icon-[mdi--cancel]'
					: 'icon-[mdi--check-circle-outline]'
	);

	async function forceStop() {
		confirmingForce = false;
		await watch.forceStop();
	}
</script>

<Dialog.Root
	open={reveal.open}
	onOpenChange={(open) => {
		if (!open) closePowerOperation();
	}}
>
	<Dialog.Content
		class="flex max-h-[85vh] flex-col gap-0 overflow-hidden p-0 sm:max-w-3xl"
		controlsClass="top-5 right-5"
	>
		<Dialog.Header class="border-b px-6 py-5 pr-12 text-left">
			<Dialog.Title>
				<SpanWithIcon
					icon={powerActionIcon(op?.action ?? 'reboot')}
					size="h-5 w-5"
					gap="gap-2"
					title={op ? powerOperationLabel(op) : 'Host Power'}
				/>
			</Dialog.Title>
			<Dialog.Description>
				{node} · Operation {id}{op ? ` · ${powerSourceLabel(op)}` : ''}
			</Dialog.Description>
		</Dialog.Header>
		{#if !op && !watch.unavailable && !watch.error}
			<Pending label="Loading the operation…" />
		{:else}
			<div class="min-h-0 space-y-5 overflow-y-auto px-6 py-5 text-sm">
				<div class="flex flex-wrap items-center justify-between gap-2">
					<p
						role="status"
						aria-live="polite"
						class="flex items-center gap-2 font-medium"
						class:text-destructive={failed}
					>
						<span class="h-4 w-4 shrink-0 {icon}"></span>
						{headline}
					</p>
					{#if op?.finishedAt}
						<span class="text-muted-foreground text-xs">{convertDbTime(op.finishedAt)}</span>
					{:else if op?.startedAt}
						<span class="text-muted-foreground text-xs">Started {convertDbTime(op.startedAt)}</span>
					{/if}
				</div>
				{#if watch.error && !watch.unavailable}
					<p class="text-destructive" role="alert">{watch.error}</p>
				{/if}
				{#if watch.actionError}<p class="text-destructive" role="alert">{watch.actionError}</p>{/if}
				{#if op?.error}
					<p class="border-destructive/30 text-destructive rounded-md border p-3" role="alert">
						{powerReason(op.error)}
					</p>
				{/if}
				{#if watch.message || note}
					<p class="text-muted-foreground">{[watch.message, note].filter(Boolean).join(' ')}</p>
				{/if}
				{#if watch.waitingGuest}
					{@const guest = watch.waitingGuest}
					<div class="space-y-1 rounded-md border border-amber-500/40 p-3" role="alert">
						<p class="font-medium">{powerWaitingText(guest, watch.nodeName)}</p>
						{#if guest.error}
							<p class="text-muted-foreground text-xs break-words">{powerReason(guest.error)}</p>
						{/if}
						<p class="text-muted-foreground text-xs">
							{guest.plan === 'stop'
								? 'Retry it, skip it and carry on with the other guests, or abort.'
								: 'Retry it, skip it (it’s shut down with the other guests instead), or abort.'}
							{op?.maintenance
								? 'Aborting leaves the host running and the node in maintenance; guests already moved or stopped stay that way.'
								: 'Aborting leaves the host running and the guests already stopped stay stopped.'}
						</p>
					</div>
				{/if}
				{#if steps.length}
					<ol class="grid gap-2 rounded-md border px-3 py-2.5" aria-label="Progress">
						{#each steps as step (step.id)}
							<li
								class="flex items-center gap-2.5"
								class:text-muted-foreground={step.state === 'pending'}
								aria-current={step.state === 'current' ? 'step' : undefined}
							>
								<span class="h-4 w-4 shrink-0 {STEP_ICONS[step.state]}" aria-hidden="true"></span>
								<span class="min-w-0 flex-1">{step.label}</span>
								{#if step.detail}<span class="text-muted-foreground text-xs">{step.detail}</span
									>{/if}
							</li>
						{/each}
					</ol>
				{/if}
				{#if op?.guests.length}
					<div class="max-h-72 overflow-auto rounded-md border">
						<table class="w-full text-left text-xs">
							<thead class="bg-muted text-muted-foreground sticky top-0">
								<tr>
									<th class="px-3 py-1.5 font-medium">Step</th>
									<th class="px-3 py-1.5 font-medium">Guest</th>
									<th class="px-3 py-1.5 font-medium">Type</th>
									<th class="px-3 py-1.5 font-medium">Result</th>
									<th class="px-3 py-1.5 font-medium">Task</th>
								</tr>
							</thead>
							<tbody class="divide-y">
								{#each op.guests as guest (guest.id)}
									{@const state = powerGuestState(guest)}
									{@const away = watch.awayNote(guest)}
									<tr>
										<td class="px-3 py-1.5">{guest.step}</td>
										<td class="px-3 py-1.5 break-all">
											<a class="hover:underline" href={powerGuestHref(node, guest)}>
												{guest.name || guest.guestId}
											</a>
											<span class="text-muted-foreground">({guest.guestId})</span>
										</td>
										<td class="px-3 py-1.5">{powerGuestTypeLabel(guest.guestType)}</td>
										<td class="px-3 py-1.5 {GUEST_TONES[state]}">
											<span class="inline-flex items-center gap-1">
												{#if state === 'stopping' || state === 'moving'}<span
														class="icon-[mdi--loading] h-3 w-3 animate-spin"
														aria-hidden="true"
													></span>{/if}
												{powerGuestStatusText(guest, watch.nodeName)}
											</span>
											{#if away}
												<span
													class="block {away.state === 'failed'
														? 'text-destructive'
														: 'text-muted-foreground'}"
												>
													{#if away.state === 'moving'}<span
															class="icon-[mdi--loading] mr-1 inline-block h-3 w-3 animate-spin align-[-2px]"
															aria-hidden="true"
														></span>{/if}{away.text}
												</span>
											{/if}
											{#if guest.error && (state === 'failed' || state === 'skipped')}
												<span class="text-muted-foreground block break-words">
													{powerReason(guest.error)}
												</span>
											{/if}
										</td>
										<td class="text-muted-foreground px-3 py-1.5">{guest.taskId ?? '—'}</td>
									</tr>
								{/each}
							</tbody>
						</table>
					</div>
				{:else if op && !watch.active}
					<p class="text-muted-foreground">No guests were running.</p>
				{/if}
				{#if watch.started}
					<section class="space-y-1 border-t pt-4" aria-label="Started guests">
						{#if !watch.started.length}
							<p class="text-muted-foreground">Every guest that was running is running again.</p>
						{/if}
						{#each watch.started as guest (`${guest.guestType}:${guest.guestId}`)}
							<p class="flex flex-wrap gap-x-2">
								<span class="font-medium">{guest.name || guest.guestId}</span>
								{#if guest.error}
									<span class="text-destructive">{powerStartError(guest.error)}</span>
								{:else}
									<span class="text-muted-foreground">Start queued (task {guest.taskId})</span>
								{/if}
							</p>
						{/each}
					</section>
				{/if}
			</div>
		{/if}
		{#if op && (watch.active || watch.showStart || watch.showAway)}
			<Dialog.Footer class="flex-wrap items-center border-t px-6 py-4">
				{#if confirmingForce && watch.draining}
					<p class="text-muted-foreground mr-auto text-xs">
						Power off the guests that are still running, without waiting? Unsaved data in them may
						be lost.
					</p>
					<Button variant="outline" onclick={() => (confirmingForce = false)}>Back</Button>
					<Button variant="destructive" disabled={!!watch.busy} onclick={forceStop}>
						{watch.busy === 'force' ? 'Forcing…' : 'Force stop'}
					</Button>
				{:else if op.status === 'needs_attention'}
					<Button
						variant="outline"
						disabled={!canManage || !!watch.busy}
						title={canManage ? undefined : denied}
						onclick={() => watch.resume('abort')}
					>
						{watch.busy === 'abort' ? 'Aborting…' : 'Abort'}
					</Button>
					<Button
						variant="outline"
						disabled={!canManage || !!watch.busy}
						title={canManage ? undefined : denied}
						onclick={() => watch.resume('skip')}
					>
						{watch.busy === 'skip' ? 'Skipping…' : 'Skip'}
					</Button>
					<Button
						disabled={!canManage || !!watch.busy}
						title={canManage ? undefined : denied}
						onclick={() => watch.resume('retry')}
					>
						{watch.busy === 'retry' ? 'Retrying…' : 'Retry'}
					</Button>
				{:else if watch.active}
					{#if watch.draining}
						<Button
							variant="outline"
							disabled={!canManage || !!watch.busy}
							title={canManage ? undefined : denied}
							onclick={() => (confirmingForce = true)}
						>
							Force stop now
						</Button>
					{/if}
					{#if watch.cancellable}
						<Button
							variant="outline"
							disabled={!canManage || !!watch.busy}
							title={canManage ? undefined : denied}
							onclick={() => watch.cancel()}
						>
							{watch.busy === 'cancel' ? 'Cancelling…' : 'Cancel'}
						</Button>
					{/if}
				{:else}
					{#if watch.homeMaintenance}
						<Button
							variant="outline"
							disabled={!canManage || !!watch.busy || watch.exiting}
							title={canManage ? undefined : denied}
							onclick={() => watch.exitMaintenance()}
						>
							{watch.exiting ? 'Exiting…' : 'Exit maintenance'}
						</Button>
					{/if}
					{#if watch.showStart}
						<Button
							variant={watch.movable.length ? 'outline' : 'default'}
							disabled={!canManage || !!watch.busy}
							title={canManage ? undefined : denied}
							onclick={() => watch.startGuests()}
						>
							{watch.busy === 'start' ? 'Starting…' : 'Start guests'}
						</Button>
					{/if}
					{#if watch.movable.length}
						<Button
							disabled={!canManage ||
								!!watch.busy ||
								watch.movingBack ||
								watch.exiting ||
								watch.inMaintenance}
							title={!canManage
								? denied
								: watch.inMaintenance
									? `Exit maintenance on ${node} first.`
									: undefined}
							onclick={() => watch.moveBack()}
						>
							{watch.movingBack ? 'Moving back…' : 'Move back'}
						</Button>
					{/if}
				{/if}
			</Dialog.Footer>
		{/if}
	</Dialog.Content>
</Dialog.Root>
