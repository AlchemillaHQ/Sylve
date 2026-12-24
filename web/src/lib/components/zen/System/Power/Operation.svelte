<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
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
		type PowerMoveState,
		type PowerStepState,
		usePowerOperation
	} from '$lib/stores/power.svelte';
	import { format } from 'date-fns';
	import { untrack } from 'svelte';
	import FooterButton from './FooterButton.svelte';
	import Pending from './Pending.svelte';

	let { node, id }: { node: string; id: number } = $props();

	const { watch, reveal } = usePowerOperation(
		untrack(() => node),
		untrack(() => id)
	);
	let confirmingForce = $state(false);

	const op = $derived(watch.op);
	const blocked = $derived(
		canManagePower(node) ? '' : 'You don’t have permission to power this node off'
	);
	const steps = $derived(op ? powerSteps(op) : []);
	const counts = $derived(watch.counts);
	const offline = $derived(watch.unreachable && watch.hostGoingDown);

	const STEP_ICONS: Record<PowerStepState, string> = {
		done: 'icon-[lucide--circle-check] text-emerald-600 dark:text-emerald-400',
		current: 'icon-[lucide--loader-circle] animate-spin',
		attention: 'icon-[lucide--circle-alert] text-amber-600 dark:text-amber-400',
		pending: 'icon-[lucide--circle-dashed] text-muted-foreground',
		failed: 'icon-[lucide--circle-x] text-destructive',
		stopped: 'icon-[lucide--circle-slash] text-muted-foreground'
	};
	const STEP_TEXT: Record<PowerStepState, string> = {
		done: 'Done',
		current: 'In progress',
		attention: 'Needs a decision',
		pending: 'Not started',
		failed: 'Failed',
		stopped: 'Stopped'
	};
	const GUEST_ICONS: Record<PowerGuestState, string> = {
		waiting: 'icon-[lucide--circle-dashed] text-muted-foreground',
		stopping: 'icon-[lucide--loader-circle] animate-spin',
		stopped: 'icon-[lucide--circle-check] text-emerald-600 dark:text-emerald-400',
		forced: 'icon-[lucide--zap] text-amber-600 dark:text-amber-400',
		already: 'icon-[lucide--circle-minus] text-muted-foreground',
		moving: 'icon-[lucide--loader-circle] animate-spin',
		handed_off: 'icon-[lucide--circle-arrow-right] text-emerald-600 dark:text-emerald-400',
		migrated: 'icon-[lucide--circle-arrow-right] text-emerald-600 dark:text-emerald-400',
		failed: 'icon-[lucide--circle-x] text-destructive',
		skipped: 'icon-[lucide--circle-slash] text-muted-foreground'
	};

	const tone = $derived(
		watch.unavailable
			? 'bad'
			: !op || watch.active
				? op?.status === 'needs_attention'
					? 'warn'
					: offline && op?.action === 'poweroff'
						? 'off'
						: 'busy'
				: op.status === 'success'
					? 'good'
					: op.status === 'cancelled'
						? 'warn'
						: 'bad'
	);
	const status = $derived.by(() => {
		if (!op) {
			if (watch.unavailable) return 'This Operation Isn’t Available';
			return 'Couldn’t Load the Operation. Retrying…';
		}
		if (offline) {
			if (op.action === 'reboot') return `Waiting for ${node} to Come Back…`;
			if (op.action === 'poweroff') return 'Powered Off';
			return 'Shutting Down';
		}
		if (watch.unreachable) return 'Connection Lost. Reconnecting…';
		if (op.status === 'needs_attention') return 'Waiting for Your Decision';
		if (watch.active) {
			const progress = counts ? ` (${counts.done}/${counts.total})` : '';
			return `${powerPhaseLabel(op)}${progress}…`;
		}
		switch (op.status) {
			case 'success':
				if (op.action === 'reboot') return 'Rebooted';
				if (op.action === 'drain') return 'All Guests Stopped';
				if (op.action === 'maintenance')
					return watch.inMaintenance ? 'In Maintenance' : 'Out of Maintenance';
				return 'Powered Off and Started Again';
			case 'cancelled':
				return 'Cancelled';
			case 'interrupted':
				return 'Interrupted';
			default:
				return 'Failed';
		}
	});
	const note = $derived.by(() => {
		if (!op) return '';
		if (offline && op.action === 'reboot')
			return op.maintenance && !op.exitAfterBoot
				? `This picks up again when ${node} answers. It stays in maintenance until you exit it.`
				: `This picks up again when ${node} answers. Guests set to start at boot start then.`;
		if (offline && op.action === 'poweroff')
			return 'It stays off until someone powers it on. Guests set to start at boot start then.';
		if (watch.draining) return 'Guests that don’t shut down in time are forced off.';
		if (!watch.active && watch.movable.length) {
			return watch.inMaintenance
				? 'Nothing starts here until you exit maintenance. After that, Move Back brings the guests that were moved to other nodes back here.'
				: 'Move Back brings the guests that were moved to other nodes back here, one at a time.';
		}
		if (op.action === 'maintenance' && op.status === 'success' && watch.inMaintenance)
			return 'Nothing starts here until you exit maintenance.';
		if (watch.showStart) {
			return op.action === 'reboot' && op.status === 'success'
				? 'Guests set to start at boot were started again. Start Guests starts the others that were running before.'
				: 'Start Guests starts every guest that was running before, in startup order.';
		}
		return '';
	});

	const MOVE_ICONS: Record<PowerMoveState, string> = {
		waiting: 'icon-[lucide--circle-dashed] text-muted-foreground',
		moving: 'icon-[lucide--loader-circle] animate-spin',
		back: 'icon-[lucide--circle-check] text-emerald-600 dark:text-emerald-400',
		failed: 'icon-[lucide--circle-x] text-destructive'
	};
	function when(value: string | null | undefined): string {
		return value ? format(new Date(value), 'MMM d, yyyy, HH:mm') : '';
	}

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
		class="flex max-h-[min(44rem,calc(100dvh-2rem))] flex-col gap-0 overflow-hidden p-0 sm:max-w-3xl"
		showCloseButton={false}
	>
		<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
			<Dialog.Header class="min-w-0 text-left">
				<Dialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
					<span
						class="{powerActionIcon(
							op?.maintenance && op.action !== 'reboot' && op.action !== 'poweroff'
								? 'maintenance'
								: (op?.action ?? 'reboot'),
							true
						)} text-zen-highlight-foreground size-5 shrink-0"
						aria-hidden="true"
					></span>
					<span class="min-w-0 break-all">
						{op ? `${powerOperationLabel(op)} · ${node}` : node}
					</span>
				</Dialog.Title>
				<Dialog.Description class="text-muted-foreground text-xs">
					Operation {id}{op ? ` · ${powerSourceLabel(op)}` : ''}{op?.finishedAt
						? ` · Finished ${when(op.finishedAt)}`
						: op?.startedAt
							? ` · Started ${when(op.startedAt)}`
							: ''}
				</Dialog.Description>
			</Dialog.Header>
			<Dialog.Close>
				{#snippet child({ props })}
					<Button {...props} variant="ghost" size="icon" class="size-9 shrink-0">
						<span class="icon-[lucide--x] size-5" aria-hidden="true"></span>
						<span class="sr-only">Close</span>
					</Button>
				{/snippet}
			</Dialog.Close>
		</div>
		<ScrollArea
			class="flex min-h-0 flex-1 flex-col"
			fade
			scrollbarYClasses="hidden"
			viewportProps={{ class: 'min-h-0 flex-1 overscroll-contain' }}
		>
			{#if !op && !watch.unavailable && !watch.error}
				<Pending label="Loading the operation…" />
			{:else}
				<div class="space-y-4 p-4 text-sm">
					<div class="grid gap-1">
						<p
							class="flex items-center gap-2 font-medium {tone === 'bad' ? 'text-destructive' : ''}"
							role="status"
							aria-live="polite"
						>
							<span
								class="size-4 shrink-0 {tone === 'busy'
									? 'icon-[lucide--loader-circle] animate-spin'
									: tone === 'good'
										? 'icon-[lucide--circle-check] text-emerald-600 dark:text-emerald-400'
										: tone === 'warn'
											? 'icon-[lucide--circle-alert] text-amber-600 dark:text-amber-400'
											: tone === 'off'
												? 'icon-[lucide--power-off] text-muted-foreground'
												: 'icon-[lucide--circle-alert]'}"
								aria-hidden="true"
							></span>
							{status}
						</p>
						{#if watch.message || note}
							<p class="text-muted-foreground text-xs">
								{[watch.message, note].filter(Boolean).join(' ')}
							</p>
						{/if}
					</div>

					{#if watch.error && !watch.unavailable}
						<p class="text-destructive" role="alert">{watch.error}</p>
					{/if}
					{#if watch.actionError}<p class="text-destructive" role="alert">
							{watch.actionError}
						</p>{/if}
					{#if op?.error}
						<p
							class="border-destructive/30 text-destructive rounded-md border px-3 py-2.5"
							role="alert"
						>
							{powerReason(op.error)}
						</p>
					{/if}

					{#if watch.waitingGuest}
						{@const guest = watch.waitingGuest}
						<div class="space-y-1 rounded-md border border-amber-500/40 px-3 py-2.5" role="alert">
							<p class="font-medium">{powerWaitingText(guest, watch.nodeName)}</p>
							{#if guest.error}
								<p class="text-muted-foreground text-xs break-words">{powerReason(guest.error)}</p>
							{/if}
							<p class="text-muted-foreground text-xs">
								{guest.plan === 'stop'
									? 'Retry it, skip it and carry on with the others, or abort.'
									: 'Retry it, skip it (it’s shut down with the other guests instead), or abort.'}
								{op?.maintenance
									? 'Aborting leaves the host running and the node in maintenance; guests already moved or stopped stay that way.'
									: 'Aborting leaves the host running; guests already stopped stay stopped.'}
							</p>
						</div>
					{/if}

					{#if steps.length}
						<ol class="grid gap-2 rounded-md border px-3 py-2.5" aria-label="Progress">
							{#each steps as step (step.id)}
								<li
									class="flex items-center gap-2.5 {step.state === 'pending'
										? 'text-muted-foreground'
										: ''}"
									aria-current={step.state === 'current' ? 'step' : undefined}
								>
									<span class="size-4 shrink-0 {STEP_ICONS[step.state]}" aria-hidden="true"></span>
									<span class="min-w-0 flex-1 truncate">{step.label}</span>
									{#if step.detail}
										<span class="text-muted-foreground text-xs tabular-nums">{step.detail}</span>
									{/if}
									<span class="sr-only">{STEP_TEXT[step.state]}</span>
								</li>
							{/each}
						</ol>
					{/if}

					{#if op?.guests.length}
						<div class="overflow-hidden rounded-md border">
							<ScrollArea
								fade
								scrollbarYClasses="hidden"
								viewportProps={{ class: 'max-h-72 overscroll-contain' }}
							>
								<table class="w-full text-left text-xs">
									<thead
										class="text-muted-foreground sticky top-0 z-10 [&_th]:bg-muted [&_th]:shadow-[inset_0_-1px_0_var(--border)]"
									>
										<tr>
											<th class="w-12 px-3 py-2 font-medium">Step</th>
											<th class="px-3 py-2 font-medium">Guest</th>
											<th class="px-3 py-2 font-medium">Result</th>
											<th class="hidden px-3 py-2 font-medium sm:table-cell">Task</th>
										</tr>
									</thead>
									<tbody class="divide-y">
										{#each op.guests as guest (guest.id)}
											{@const state = powerGuestState(guest)}
											{@const away = watch.awayNote(guest)}
											<tr>
												<td class="px-3 py-2 tabular-nums">{guest.step}</td>
												<td class="px-3 py-2">
													<a
														class="font-medium break-all hover:underline"
														href={powerGuestHref(node, guest)}>{guest.name || guest.guestId}</a
													>
													<span
														class="bg-muted text-muted-foreground ml-1.5 rounded px-1.5 text-[11px] leading-5"
														>{powerGuestTypeLabel(guest.guestType)} {guest.guestId}</span
													>
												</td>
												<td class="px-3 py-2">
													<span class="flex items-center gap-1.5">
														<span class="size-3.5 shrink-0 {GUEST_ICONS[state]}" aria-hidden="true"
														></span>
														{powerGuestStatusText(guest, watch.nodeName)}
													</span>
													{#if away}
														<span
															class="mt-0.5 flex items-center gap-1.5 {away.state === 'failed'
																? 'text-destructive'
																: 'text-muted-foreground'}"
														>
															<span
																class="size-3.5 shrink-0 {away.state === 'away'
																	? 'icon-[lucide--corner-down-right]'
																	: MOVE_ICONS[away.state]}"
																aria-hidden="true"
															></span>
															{away.text}
														</span>
													{/if}
													{#if guest.error && (state === 'failed' || state === 'skipped')}
														<span class="text-muted-foreground mt-0.5 block break-words">
															{powerReason(guest.error)}
														</span>
													{/if}
												</td>
												<td
													class="text-muted-foreground hidden px-3 py-2 tabular-nums sm:table-cell"
												>
													{guest.taskId ?? '—'}
												</td>
											</tr>
										{/each}
									</tbody>
								</table>
							</ScrollArea>
						</div>
					{:else if op && !watch.active}
						<p class="text-muted-foreground">No guests were running.</p>
					{/if}

					{#if watch.started}
						<div class="space-y-1.5 border-t pt-4" aria-label="Started guests">
							{#if !watch.started.length}
								<p class="text-muted-foreground">Every guest that was running is running again.</p>
							{/if}
							{#each watch.started as guest (`${guest.guestType}:${guest.guestId}`)}
								<p class="flex flex-wrap items-center gap-x-2">
									<span
										class="size-4 shrink-0 {guest.error
											? 'icon-[lucide--circle-x] text-destructive'
											: 'icon-[lucide--circle-play] text-emerald-600 dark:text-emerald-400'}"
										aria-hidden="true"
									></span>
									<span class="font-medium">{guest.name || guest.guestId}</span>
									<span class={guest.error ? 'text-destructive' : 'text-muted-foreground'}>
										{guest.error
											? powerStartError(guest.error)
											: `Start queued as task ${guest.taskId}`}
									</span>
								</p>
							{/each}
						</div>
					{/if}

					{#if confirmingForce && watch.draining}
						<p class="flex gap-2 border-t pt-4" role="alert">
							<span
								class="icon-[lucide--triangle-alert] mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-400"
								aria-hidden="true"
							></span>
							Power off the guests that are still running, without waiting? Unsaved data in them may be
							lost.
						</p>
					{/if}
				</div>
			{/if}
		</ScrollArea>
		{#if op && (watch.active || watch.showStart || watch.showAway)}
			<div class="flex shrink-0 flex-wrap justify-end gap-2 border-t p-4">
				{#if confirmingForce && watch.draining}
					<Button variant="outline" onclick={() => (confirmingForce = false)}>Back</Button>
					<FooterButton
						label="Force Stop"
						busyLabel="Forcing…"
						busy={watch.busy === 'force'}
						disabled={!!watch.busy}
						variant="destructive"
						onclick={() => void forceStop()}
					/>
				{:else if op.status === 'needs_attention'}
					<FooterButton
						label="Abort"
						busyLabel="Aborting…"
						busy={watch.busy === 'abort'}
						disabled={!!watch.busy}
						{blocked}
						variant="outline"
						onclick={() => void watch.resume('abort')}
					/>
					<FooterButton
						label="Skip"
						busyLabel="Skipping…"
						busy={watch.busy === 'skip'}
						disabled={!!watch.busy}
						{blocked}
						variant="outline"
						onclick={() => void watch.resume('skip')}
					/>
					<FooterButton
						label="Retry"
						busyLabel="Retrying…"
						busy={watch.busy === 'retry'}
						disabled={!!watch.busy}
						{blocked}
						onclick={() => void watch.resume('retry')}
					/>
				{:else if watch.active}
					{#if watch.draining}
						<FooterButton
							label="Force Stop Now"
							busyLabel="Forcing…"
							disabled={!!watch.busy}
							{blocked}
							variant="outline"
							onclick={() => (confirmingForce = true)}
						/>
					{/if}
					{#if watch.cancellable}
						<FooterButton
							label="Cancel"
							busyLabel="Cancelling…"
							busy={watch.busy === 'cancel'}
							disabled={!!watch.busy}
							{blocked}
							variant="outline"
							onclick={() => void watch.cancel()}
						/>
					{/if}
				{:else}
					{#if watch.homeMaintenance}
						<FooterButton
							label="Exit Maintenance"
							busyLabel="Exiting…"
							busy={watch.exiting}
							disabled={!!watch.busy || watch.exiting}
							{blocked}
							variant="outline"
							onclick={() => void watch.exitMaintenance()}
						/>
					{/if}
					{#if watch.showStart}
						<FooterButton
							label="Start Guests"
							busyLabel="Starting…"
							busy={watch.busy === 'start'}
							disabled={!!watch.busy}
							{blocked}
							variant={watch.movable.length ? 'outline' : 'default'}
							onclick={() => void watch.startGuests()}
						/>
					{/if}
					{#if watch.movable.length}
						<FooterButton
							label="Move Back"
							busyLabel="Moving Back…"
							busy={watch.movingBack}
							disabled={!!watch.busy || watch.movingBack || watch.exiting}
							blocked={blocked || (watch.inMaintenance ? `Exit maintenance on ${node} first` : '')}
							onclick={() => void watch.moveBack()}
						/>
					{/if}
				{/if}
			</div>
		{/if}
	</Dialog.Content>
</Dialog.Root>
