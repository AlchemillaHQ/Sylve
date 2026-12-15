<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { replaceState } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { storage } from '$lib';
	import {
		cancelHostUpdate,
		getHostUpdateJob,
		getHostUpdateLogs,
		startHostUpdate
	} from '$lib/api/system/updates';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import { connection, planRestart } from '$lib/stores/api.svelte';
	import {
		hostUpdateReason,
		type HostUpdateJob,
		type HostUpdates
	} from '$lib/types/system/updates';
	import { isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { format } from 'date-fns';
	import { useInterval } from 'runed';
	import { onMount, untrack } from 'svelte';
	import Toggle from '../../VMs/Create/Toggle.svelte';
	import Fact from '../../VMs/VM/Fact.svelte';
	import {
		codeOf,
		impactOf,
		isRunning,
		jobIcon,
		jobTitle,
		phaseLabel,
		reasonOf,
		restartsSylve,
		stepOf,
		stepsOf,
		SUPERUSER_ONLY,
		unreachable,
		type Step
	} from './updates';

	type StepState = 'done' | 'current' | 'pending' | 'failed' | 'stopped' | 'skipped';

	let {
		hostname,
		jobId,
		canChange,
		bootEnvironmentSupported,
		executable = '',
		onChanged,
		onClose
	}: {
		hostname: string;
		jobId: number;
		canChange: boolean;
		bootEnvironmentSupported: boolean;
		executable?: string;
		onChanged: () => Promise<HostUpdates | null>;
		onClose: () => void;
	} = $props();

	const LOG_TAIL = 256 << 10;
	const LOG_CHUNK = 64 << 10;
	const AGAIN = [
		'host_update_plan_stale',
		'host_update_plan_not_found',
		'host_update_plan_changed_after_pkg'
	];
	const STEP_ICONS: Record<StepState, string> = {
		done: 'icon-[lucide--circle-check] text-emerald-600 dark:text-emerald-400',
		current: 'icon-[lucide--loader-circle] animate-spin',
		pending: 'icon-[lucide--circle-dashed] text-muted-foreground',
		failed: 'icon-[lucide--circle-x] text-destructive',
		stopped: 'icon-[lucide--circle-slash] text-muted-foreground',
		skipped: 'icon-[lucide--circle-minus] text-amber-600 dark:text-amber-400'
	};
	const STEP_TEXT: Record<StepState, string> = {
		done: 'Done',
		current: 'In progress',
		pending: 'Not started',
		failed: 'Failed',
		stopped: 'Stopped',
		skipped: 'Didn’t run'
	};

	const controller = new AbortController();
	const options = () => ({ hostname, signal: controller.signal });

	let current = $state(untrack(() => jobId));
	let job = $state.raw<HostUpdateJob | null>(null);
	let logs = $state('');
	let logError = $state('');
	let logsOpen = $state(false);
	let output = $state<HTMLPreElement | null>(null);
	let pinned = true;
	let offset = 0;
	let logsDone = false;
	let opened = false;
	let loading = $state(false);
	let error = $state('');
	let actionError = $state('');
	let startCode = $state('');
	let unavailable = $state(false);
	let reconnecting = $state(false);
	let failures = 0;
	let retryAt = 0;
	let applying = $state(false);
	let previewing = $state(false);
	let cancelling = $state(false);
	let acknowledged = $state(false);
	let bootEnvironment = $state(untrack(() => bootEnvironmentSupported));
	let now = $state(Date.now());
	let deadline = $state(0);
	let seen = $state<Step['id'] | ''>('');
	let ownsRestart = false;

	let running = $derived(!unavailable && isRunning(job));
	let applyJob = $derived(Boolean(job?.action.endsWith('-apply')));
	let plan = $derived(job?.plan ?? null);
	let changes = $derived(plan?.transaction.changes ?? []);
	let code = $derived(job ? codeOf(job.error) : '');
	let stoppedAfterPkg = $derived(code === 'host_update_plan_changed_after_pkg');
	let cancellable = $derived(
		running &&
			Boolean(job) &&
			(!applyJob ||
				['queued', 'verifying', 'snapshotting', 'downloading'].includes(job?.phase ?? ''))
	);
	let previewReady = $derived(
		Boolean(job?.action.endsWith('-preview') && job.status === 'success' && plan)
	);
	let emptyPreview = $derived(
		job?.action === 'packages-preview' && job.status === 'success' && !plan
	);
	let expired = $derived(!plan || deadline <= now);
	let minutesLeft = $derived(Math.max(1, Math.ceil((deadline - now) / 60_000)));
	let impact = $derived(impactOf(plan, executable));
	let needsAck = $derived(impact.length > 0);
	let again = $derived(
		!running &&
			Boolean(plan) &&
			((previewReady && expired) || AGAIN.includes(startCode) || (applyJob && AGAIN.includes(code)))
	);
	let applyBlock = $derived(
		!canChange ? SUPERUSER_ONLY : needsAck && !acknowledged ? 'Confirm the impact first' : ''
	);
	let tone = $derived(
		unavailable
			? 'bad'
			: running
				? 'busy'
				: job?.status === 'success'
					? 'good'
					: job?.status === 'cancelled' || job?.status === 'interrupted' || stoppedAfterPkg
						? 'warn'
						: 'bad'
	);
	let steps = $derived(stepsOf(job));
	let at = $derived(job && running ? stepOf(job.phase) : stoppedAfterPkg ? 'install' : seen);
	let showSteps = $derived(
		steps.length > 0 && (running || job?.status === 'success' || Boolean(at))
	);
	let bootEnvironmentName = $derived(
		job?.result.match(/Pre-update boot environment: (\S+?)\./)?.[1] ?? ''
	);
	let rebootNeeded = $derived(Boolean(job?.result.includes('Host reboot recommended.')));
	let status = $derived.by(() => {
		if (!job) {
			if (unavailable) return 'This Job Isn’t Available';
			return error ? 'Couldn’t Load the Job. Retrying…' : 'Loading…';
		}
		if (reconnecting) {
			return restartsSylve(plan)
				? 'Sylve Is Restarting. Reconnecting…'
				: 'Connection Lost. Reconnecting…';
		}
		if (running) return `${phaseLabel(job)}…`;
		if (emptyPreview) return 'Everything Is Up to Date';
		if (job.status === 'cancelled') return 'Stopped';
		if (job.status === 'interrupted') return 'Interrupted';
		if (stoppedAfterPkg) return 'Stopped After Upgrading pkg';
		if (job.status !== 'success') return 'Failed';
		switch (job.action) {
			case 'check':
				return 'Update Check Done';
			case 'audit':
				return 'Audit Done';
			case 'packages-apply':
				return 'Upgrade Done';
			case 'sylve-apply':
				return 'Sylve Updated';
			default:
				return 'Preview Ready';
		}
	});
	let note = $derived.by(() => {
		if (!job) return '';
		if (running) {
			if (!applyJob) return '';
			return cancellable
				? 'You can stop it until installing starts.'
				: 'It can’t be stopped once installing has started.';
		}
		if (job.status !== 'success') return '';
		switch (job.action) {
			case 'check':
				return 'The package list now shows the versions you can upgrade to. Nothing was changed.';
			case 'audit':
				return 'The package list now shows any known vulnerabilities. Nothing was changed.';
			case 'packages-preview':
				return plan ? 'Includes every dependency change, removal and downgrade.' : '';
			case 'packages-apply':
				return 'Read the package messages in the output and restart services that need it.';
			default:
				return '';
		}
	});

	function stateOf(step: Step, index: number): StepState {
		if (job?.status === 'success') {
			return step.id === 'audit' && /audit unavailable|audit didn't run/.test(job.result)
				? 'skipped'
				: 'done';
		}
		const position = steps.findIndex((entry) => entry.id === at);
		if (position < 0 || index > position) return 'pending';
		if (index < position) return 'done';
		if (running) return 'current';
		return job?.status === 'cancelled' || stoppedAfterPkg ? 'stopped' : 'failed';
	}

	function deadlineOf(next: HostUpdateJob): number {
		if (!next.plan) return 0;
		return next.plan.expiresInSeconds != null
			? Date.now() + next.plan.expiresInSeconds * 1000
			: new Date(next.plan.expiresAt).getTime();
	}

	async function readLogs(requested: number, finished: boolean) {
		for (let reads = 0; reads < 16 && !logsDone; reads++) {
			const from = offset;
			const chunk = await getHostUpdateLogs(requested, from, options(), from ? 0 : LOG_TAIL);
			if (controller.signal.aborted || requested !== current) return;
			if (isAPIResponse(chunk)) {
				if (!(applyJob && unreachable(chunk.message))) {
					logError = reasonOf(chunk.message, 'The command output isn’t available.');
				}
				return;
			}
			if (!from && chunk.start > 0) logs = '… earlier output not shown …\n';
			logs = (logs + chunk.text).slice(-(1 << 20));
			offset = chunk.next;
			logError = '';
			logsDone = finished && chunk.next === from;
			if (chunk.next - from < LOG_CHUNK) break;
		}
	}

	async function refresh() {
		if (loading || controller.signal.aborted) return;
		loading = true;
		const requested = current;
		try {
			const result = job && !running ? job : await getHostUpdateJob(requested, options());
			if (controller.signal.aborted || requested !== current) return;
			if (isAPIResponse(result)) {
				reconnecting = applyJob && running && unreachable(result.message);
				error = reconnecting ? '' : reasonOf(result.message, 'This job couldn’t be read.');
				unavailable =
					!job && ['host_update_not_found', 'record not found'].includes(result.message ?? '');
				failures++;
				retryAt = Date.now() + (reconnecting ? 2000 : Math.min(2000 * 2 ** failures, 30_000));
				return;
			}
			const ranHere = Boolean(job) && isRunning(job);
			failures = 0;
			retryAt = 0;
			reconnecting = false;
			error = '';
			job = result;
			if (result.plan) deadline = deadlineOf(result);
			const finished = !isRunning(result);
			if (!finished) seen = stepOf(result.phase);
			if (finished && ranHere) void onChanged();
			if (
				finished &&
				!opened &&
				(result.action.endsWith('-apply') || ['failed', 'interrupted'].includes(result.status))
			) {
				opened = true;
				logsOpen = true;
			}
			if (finished && ownsRestart && !connection.plannedRestart?.disconnectObserved) {
				connection.plannedRestart = null;
				ownsRestart = false;
			}
			await readLogs(requested, finished);
		} catch (cause) {
			if (!isRequestCancellation(cause)) error = 'This job couldn’t be read.';
		} finally {
			loading = false;
		}
	}

	function switchTo(next: HostUpdateJob) {
		current = next.id;
		job = next;
		deadline = deadlineOf(next);
		logs = '';
		logError = '';
		logsOpen = false;
		offset = 0;
		logsDone = false;
		opened = false;
		seen = '';
		error = '';
		actionError = '';
		startCode = '';
		failures = 0;
		retryAt = 0;
		acknowledged = false;
		void onChanged();
	}

	onMount(() => {
		void refresh();
		return () => controller.abort();
	});

	useInterval(2000, {
		callback: () => {
			now = Date.now();
			if (
				!applying &&
				!previewing &&
				!unavailable &&
				(running || !logsDone) &&
				Date.now() >= retryAt &&
				!document.hidden
			) {
				void refresh();
			}
		}
	});

	$effect(() => {
		void logs;
		void logsOpen;
		if (output && pinned) output.scrollTop = output.scrollHeight;
	});

	async function upgrade() {
		const approved = plan;
		if (!approved || applyBlock || applying || running) return;
		applying = true;
		actionError = '';
		startCode = '';
		if (restartsSylve(approved) && hostname === storage.localHostname) {
			ownsRestart = planRestart(
				'Sylve is restarting to finish the update. The page will refresh automatically.'
			);
		}
		try {
			const result = await startHostUpdate(
				approved.kind === 'sylve' ? 'sylve-apply' : 'packages-apply',
				{
					planId: approved.id,
					acknowledge: true,
					bootEnvironment:
						approved.kind === 'packages' && bootEnvironmentSupported && bootEnvironment
				},
				options()
			);
			if (controller.signal.aborted) return;
			if (isAPIResponse(result)) {
				actionError = reasonOf(result.message, 'The upgrade couldn’t be started.');
				startCode = codeOf(result.message ?? '');
				if (ownsRestart) connection.plannedRestart = null;
				ownsRestart = false;
				return;
			}
			if (ownsRestart) {
				const route = resolve(
					approved.kind === 'sylve'
						? '/[node]/system/updates/sylve'
						: '/[node]/system/updates/packages',
					{ node: hostname }
				);
				// eslint-disable-next-line svelte/no-navigation-without-resolve
				replaceState(`${route}?job=${result.id}`, page.state);
			}
			switchTo(result);
		} catch (cause) {
			if (ownsRestart) connection.plannedRestart = null;
			ownsRestart = false;
			if (!isRequestCancellation(cause)) actionError = 'The upgrade couldn’t be started.';
		} finally {
			applying = false;
		}
	}

	async function previewAgain() {
		const previous = plan;
		if (!previous || !canChange || previewing || running) return;
		previewing = true;
		actionError = '';
		try {
			const result = await startHostUpdate(
				previous.kind === 'sylve' ? 'sylve-preview' : 'packages-preview',
				previous.selection.length ? { packages: previous.selection } : {},
				options()
			);
			if (controller.signal.aborted) return;
			if (isAPIResponse(result)) {
				actionError = reasonOf(result.message, 'The preview couldn’t be started.');
				return;
			}
			switchTo(result);
		} catch (cause) {
			if (!isRequestCancellation(cause)) actionError = 'The preview couldn’t be started.';
		} finally {
			previewing = false;
		}
	}

	async function cancel() {
		if (!job || cancelling) return;
		cancelling = true;
		try {
			const result = await cancelHostUpdate(job.id, options());
			if (isAPIResponse(result) && !controller.signal.aborted) {
				actionError = reasonOf(result.message, 'The job couldn’t be stopped.');
				cancelling = false;
			}
		} catch (cause) {
			cancelling = false;
			if (!isRequestCancellation(cause)) actionError = 'The job couldn’t be stopped.';
		}
	}

	function when(value: string | null | undefined): string {
		return value ? format(new Date(value), 'MMM d, yyyy, HH:mm') : '';
	}

	function capital(value: string): string {
		return value.charAt(0).toUpperCase() + value.slice(1);
	}
</script>

{#snippet footerButton(
	label: string,
	busyLabel: string,
	busy: boolean,
	blocked: string,
	variant: 'default' | 'outline',
	onclick: () => void
)}
	{#if blocked}
		<Tooltip.Root delayDuration={300}>
			<Tooltip.Trigger>
				{#snippet child({ props })}
					<Button {...props} {variant} class="cursor-help opacity-50" aria-disabled="true">
						{label}
						<span class="sr-only">: {blocked}</span>
					</Button>
				{/snippet}
			</Tooltip.Trigger>
			<Tooltip.Content side="top" class="z-60 max-w-64 text-left text-pretty">
				{blocked}
			</Tooltip.Content>
		</Tooltip.Root>
	{:else}
		<Button {variant} class="gap-2" disabled={busy} {onclick}>
			{#if busy}
				<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
				{busyLabel}
			{:else}
				{label}
			{/if}
		</Button>
	{/if}
{/snippet}

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open) onClose();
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
						class="{jobIcon(job?.action)} text-zen-highlight-foreground size-5 shrink-0"
						aria-hidden="true"
					></span>
					{jobTitle(job?.action)}
				</Dialog.Title>
				<Dialog.Description class="text-muted-foreground text-xs">
					Job {current}{job
						? ` · ${job.actor === 'host-update-monitor' ? 'Scheduled' : job.actor}`
						: ''}{job?.finishedAt
						? ` · Finished ${when(job.finishedAt)}`
						: job
							? ` · Started ${when(job.createdAt)}`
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
										: 'icon-[lucide--circle-alert]'}"
							aria-hidden="true"
						></span>
						{status}
					</p>
					{#if note}
						<p class="text-muted-foreground text-xs">{note}</p>
					{/if}
					{#if previewReady && plan?.manager?.changes.length}
						<p class="text-muted-foreground text-xs">
							pkg is upgraded first, then the rest in the same run. If the new pkg wants different
							changes, the run stops after pkg.
						</p>
					{/if}
					{#if bootEnvironmentName}
						<p class="text-muted-foreground text-xs">
							Boot environment <span class="font-mono">{bootEnvironmentName}</span> was created first.
						</p>
					{/if}
					{#if rebootNeeded}
						<p class="text-xs text-amber-700 dark:text-amber-300">
							Reboot the host to finish the upgrade.
						</p>
					{/if}
				</div>

				{#if showSteps}
					<ol class="grid gap-2 rounded-md border px-3 py-2.5" aria-label="Progress">
						{#each steps as step, index (step.id)}
							{@const state = stateOf(step, index)}
							<li
								class="flex items-center gap-2.5 {state === 'pending'
									? 'text-muted-foreground'
									: ''}"
								aria-current={state === 'current' ? 'step' : undefined}
							>
								<span class="size-4 shrink-0 {STEP_ICONS[state]}" aria-hidden="true"></span>
								<span class="min-w-0 flex-1 truncate">
									{step.label}{#if state === 'current' && step.id === 'prepare' && job}<span
											class="text-muted-foreground"
										>
											· {phaseLabel(job)}</span
										>{/if}
								</span>
								<span class="sr-only">{STEP_TEXT[state]}</span>
							</li>
						{/each}
					</ol>
				{/if}

				{#if error && !unavailable}
					<p class="text-destructive" role="alert">{error}</p>
				{/if}

				{#if actionError}
					<p class="text-destructive" role="alert">{actionError}</p>
				{/if}

				{#if job?.error}
					<div
						class="space-y-1 rounded-md border px-3 py-2.5 {tone === 'bad'
							? 'border-destructive/30 text-destructive'
							: ''}"
						role={tone === 'bad' ? 'alert' : 'status'}
					>
						<p>{hostUpdateReason(job.error)}</p>
						{#if job.result && !stoppedAfterPkg && job.status !== 'cancelled'}
							<p class="text-xs {tone === 'bad' ? '' : 'text-muted-foreground'}">{job.result}</p>
						{/if}
					</div>
				{/if}

				{#if job?.warnings.length}
					<div class="space-y-1 rounded-md border px-3 py-2.5" role="status">
						<p class="font-medium">Finished With Warnings</p>
						{#each job.warnings as warning, index (index)}
							<p class="text-muted-foreground text-xs">{hostUpdateReason(warning)}</p>
						{/each}
					</div>
				{/if}

				{#if changes.length > 0}
					<div class="overflow-hidden rounded-md border">
						<ScrollArea
							fade
							scrollbarYClasses="hidden"
							viewportProps={{ class: 'max-h-64 overscroll-contain' }}
						>
							<table class="w-full text-left text-xs">
								<thead
									class="text-muted-foreground sticky top-0 z-10 [&_th]:bg-muted [&_th]:shadow-[inset_0_-1px_0_var(--border)]"
								>
									<tr>
										<th class="px-3 py-2 font-medium">Package</th>
										<th class="px-3 py-2 font-medium">Change</th>
										<th class="hidden px-3 py-2 font-medium sm:table-cell">Repository</th>
									</tr>
								</thead>
								<tbody class="divide-y">
									{#each changes as change (`${change.action}:${change.name}`)}
										<tr>
											<td class="px-3 py-2">
												<span class="font-medium">{change.name}</span>
												<span
													class="ml-1.5 rounded px-1.5 text-[11px] leading-5 {change.action ===
														'remove' || change.action === 'downgrade'
														? 'bg-destructive/10 text-destructive'
														: 'bg-muted text-muted-foreground'}">{capital(change.action)}</span
												>
											</td>
											<td class="px-3 py-2 font-mono">
												{change.from || '—'}
												<span class="text-muted-foreground" aria-hidden="true">→</span>
												<span class="sr-only">to</span>
												{change.to || '—'}
											</td>
											<td class="text-muted-foreground hidden px-3 py-2 sm:table-cell"
												>{change.repository || '—'}</td
											>
										</tr>
									{/each}
								</tbody>
							</table>
						</ScrollArea>
					</div>
					{#if plan?.transaction.download || plan?.transaction.space}
						<p class="text-muted-foreground text-xs">
							{[plan.transaction.download, plan.transaction.space].filter(Boolean).join(' ')}
						</p>
					{/if}
				{:else if plan?.release}
					<dl class="grid grid-cols-2 gap-x-6 gap-y-4 sm:grid-cols-4">
						<Fact
							label="Release"
							value="{plan.release.channel === 'rolling' ? 'Rolling' : 'Tagged'} {plan.release
								.version}"
						/>
						<Fact label="Built For" value="FreeBSD {plan.release.freebsd}" />
						<Fact label="Built" value={when(plan.release.builtAt)} />
						<Fact label="Commit" value={plan.release.commit.slice(0, 12)} mono />
					</dl>
				{/if}

				{#if previewReady && !running && (expired || !again)}
					<div class="space-y-3 border-t pt-4">
						{#if expired}
							<p class="text-sm" role="status">
								This preview has expired. Preview again to continue.
							</p>
						{:else}
							{#if impact.length}
								<ul class="grid gap-1.5">
									{#each impact as line (line)}
										<li class="flex gap-2">
											<span
												class="icon-[lucide--triangle-alert] mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-400"
												aria-hidden="true"
											></span>
											{line}
										</li>
									{/each}
								</ul>
							{/if}
							{#if plan?.kind === 'packages' || needsAck}
								<div class="grid gap-2 sm:grid-cols-2">
									{#if plan?.kind === 'packages'}
										<Toggle
											id="host-update-{current}-boot-environment"
											label="Create a Boot Environment First"
											help="Lets you boot back into the system as it was. It doesn’t cover separate data datasets or the EFI partition. Sylve keeps the newest three it made."
											checked={bootEnvironmentSupported && bootEnvironment}
											disabled={applying}
											blocked={bootEnvironmentSupported
												? ''
												: 'Boot environments aren’t available on this host'}
											onChange={(value) => (bootEnvironment = value)}
										/>
									{/if}
									{#if needsAck}
										<Toggle
											id="host-update-{current}-acknowledge"
											label="I Understand the Impact"
											help="Confirms you’ve read the notes above."
											checked={acknowledged}
											disabled={applying}
											onChange={(value) => (acknowledged = value)}
										/>
									{/if}
								</div>
							{/if}
							<p class="text-muted-foreground text-xs">
								Nothing is installed until you choose {plan?.kind === 'sylve'
									? 'Update and Restart'
									: 'Upgrade'}. This preview expires in {minutesLeft}
								{minutesLeft === 1 ? 'minute' : 'minutes'}.
							</p>
						{/if}
					</div>
				{/if}

				{#if logs || logError}
					<details class="border-t pt-4" bind:open={logsOpen}>
						<summary class="text-muted-foreground cursor-pointer text-xs font-medium select-none">
							Command Output
						</summary>
						<div class="mt-3 space-y-2">
							{#if logs}
								<pre
									bind:this={output}
									onscroll={() => {
										if (output) {
											pinned = output.scrollHeight - output.scrollTop - output.clientHeight < 24;
										}
									}}
									class="bg-muted/30 max-h-64 overflow-auto rounded-md border p-3 font-mono text-xs leading-5 break-all whitespace-pre-wrap">{logs}</pre>
							{/if}
							{#if logError}<p class="text-destructive text-xs">{logError}</p>{/if}
						</div>
					</details>
				{/if}
			</div>
		</ScrollArea>
		{#if cancellable || again || previewReady}
			<div class="flex shrink-0 justify-end gap-2 border-t p-4">
				{#if cancellable}
					{@render footerButton(
						'Stop',
						'Stopping…',
						cancelling,
						canChange ? '' : SUPERUSER_ONLY,
						'outline',
						() => void cancel()
					)}
				{:else if again}
					{@render footerButton(
						'Preview Again',
						'Starting…',
						previewing,
						canChange ? '' : SUPERUSER_ONLY,
						'default',
						() => void previewAgain()
					)}
				{:else}
					{@render footerButton(
						plan?.kind === 'sylve' ? 'Update and Restart' : 'Upgrade',
						'Starting…',
						applying,
						applyBlock,
						'default',
						() => void upgrade()
					)}
				{/if}
			</div>
		{/if}
	</Dialog.Content>
</Dialog.Root>
