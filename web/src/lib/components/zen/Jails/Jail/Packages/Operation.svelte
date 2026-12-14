<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import {
		cancelPackageJob,
		getJailPackages,
		getPackageJob,
		getPackageLogs,
		startPackageOperation
	} from '$lib/api/jail/packages';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import { allowed } from '$lib/stores/permissions.svelte';
	import {
		packageReason,
		safeAdvisoryURL,
		type PackageJob,
		type PackageView
	} from '$lib/types/jail/packages';
	import { isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { format } from 'date-fns';
	import { useInterval } from 'runed';
	import { onMount, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../../../Datacenter/Backups/BlockedButton.svelte';
	import Toggle from '../../../VMs/Create/Toggle.svelte';
	import { sendPower } from '../../jails';
	import { getJailPage } from '../context';
	import { isRunning, jobIcon, jobTitle, PHASES } from './packages';

	let {
		hostname,
		ctId,
		taskId,
		canApply,
		onChanged,
		onClose
	}: {
		hostname: string;
		ctId: number;
		taskId: number;
		canApply: boolean;
		onChanged: () => Promise<PackageView | null>;
		onClose: () => void;
	} = $props();

	const controller = new AbortController();
	const options = () => ({ hostname, signal: controller.signal });
	const page = getJailPage();

	let current = $state(untrack(() => taskId));
	let job = $state.raw<PackageJob | null>(null);
	let logs = $state('');
	let offset = 0;
	let logsDone = false;
	let loading = $state(false);
	let error = $state('');
	let logError = $state('');
	let applying = $state(false);
	let cancelling = $state(false);
	let snapshot = $state(false);
	let acknowledged = $state(false);
	let snapshotSupported = $state(false);
	let ready = $state(false);
	let readyReason = $state('Checking the jail…');
	let offline = $state(false);
	let starting = $state(false);
	let unavailable = $state(false);
	let now = $state(Date.now());
	let notified = 0;

	let running = $derived(!unavailable && isRunning(job));
	let cancellable = $derived(running && Boolean(job) && job?.action !== 'pkg-upgrade');
	let changes = $derived(job?.plan?.transaction.changes ?? []);
	let system = $derived(job?.scope === 'system');
	let destructive = $derived(
		changes.some((change) => change.action === 'remove' || change.action === 'downgrade')
	);
	let needsAck = $derived(system || destructive);
	let expired = $derived(job?.plan ? new Date(job.plan.expiresAt).getTime() <= now : true);
	let emptyPreview = $derived(
		job?.action === 'pkg-preview' &&
			((job.status === 'success' && !job.plan) ||
				job.error.split(':', 1)[0].trim() === 'no_eligible_packages')
	);
	let failed = $derived(
		unavailable || (!emptyPreview && (job?.status === 'failed' || job?.phase === 'failed'))
	);
	let previewReady = $derived(
		job?.action === 'pkg-preview' && job.status === 'success' && changes.length > 0
	);
	let findings = $derived(
		job?.audit?.packages.flatMap((pkg) =>
			pkg.advisories.map((advisory) => ({ ...advisory, name: pkg.name, version: pkg.version }))
		) ?? []
	);
	let applyBlock = $derived(
		!canApply
			? 'You can’t upgrade packages in this jail'
			: expired
				? 'This preview has expired. Create a new one.'
				: !ready
					? readyReason || 'Checking the jail…'
					: needsAck && !acknowledged
						? system
							? 'Confirm you’ve read what the system upgrade changes'
							: 'Confirm the removals and downgrades first'
						: ''
	);
	let status = $derived.by(() => {
		if (!job) return unavailable ? 'This Job Isn’t Available' : 'Loading…';
		if (emptyPreview) return 'Nothing to Upgrade';
		if (failed) return 'Failed';
		if (running) return `${PHASES[job.phase] ?? 'Working'}…`;
		if (job.status === 'success') {
			switch (job.action) {
				case 'pkg-preview':
					return changes.length
						? 'Preview Ready'
						: system
							? 'The System Is Up to Date'
							: 'Everything Is Up to Date';
				case 'pkg-upgrade':
					return 'Upgrade Done';
				case 'pkg-check-updates':
					return 'Update Check Done';
				case 'pkg-audit': {
					const count = job.audit?.packages.length;
					if (count === undefined) return 'Audit Done';
					return count === 0
						? 'No Known Vulnerabilities'
						: `${count} ${count === 1 ? 'Package Is' : 'Packages Are'} Vulnerable`;
				}
			}
		}
		return PHASES[job.phase] ?? 'Done';
	});

	async function refresh(recheck = false) {
		if (loading || controller.signal.aborted) return;
		loading = true;
		const requested = current;
		try {
			const result = job && !running ? job : await getPackageJob(ctId, requested, options());
			if (controller.signal.aborted || requested !== current) return;
			if (isAPIResponse(result)) {
				error = packageReason(result.message, 'This package job isn’t available.');
				ready = false;
				unavailable = !job;
				return;
			}
			job = result;
			error = '';
			const finished = !isRunning(result);
			const justFinished = finished && notified !== requested;
			if (justFinished) notified = requested;
			if (
				finished &&
				(justFinished || recheck) &&
				result.action === 'pkg-preview' &&
				result.status === 'success' &&
				(result.plan?.transaction.changes.length ?? 0) > 0 &&
				!expired
			) {
				const view = (await onChanged()) ?? (await getJailPackages(ctId, options()));
				if (controller.signal.aborted || requested !== current) return;
				const usable = view && !isAPIResponse(view) ? view : null;
				offline = Boolean(usable?.offline);
				ready = Boolean(
					usable?.ready && !usable.offline && !usable.sharedSystem && !usable.readOnly
				);
				snapshotSupported = ready && Boolean(usable?.snapshotSupported);
				if (!snapshotSupported) snapshot = false;
				else if (justFinished) snapshot = result.scope === 'system';
				readyReason = !usable
					? packageReason(
							view && isAPIResponse(view) ? view.message : '',
							'The jail couldn’t be checked.'
						)
					: usable.offline
						? 'Start the jail to apply this preview'
						: !usable.ready
							? packageReason(usable.reason || 'package_operation_in_progress')
							: usable.sharedSystem
								? packageReason('package_shared_system_mount_unsupported')
								: usable.readOnly
									? packageReason('package_root_readonly')
									: '';
			} else if (justFinished) {
				await onChanged();
			}
			if (logsDone) return;
			const chunk = await getPackageLogs(ctId, requested, offset, options());
			if (controller.signal.aborted || requested !== current) return;
			if (isAPIResponse(chunk)) {
				logError = packageReason(chunk.message, 'The command output isn’t available.');
				logsDone = finished;
				return;
			}
			logs = (logs + chunk.text).slice(-(1 << 20));
			logsDone = finished && chunk.next === offset;
			offset = chunk.next;
			logError = '';
		} catch (cause) {
			if (!isRequestCancellation(cause)) error = 'This package job couldn’t be read.';
		} finally {
			loading = false;
		}
	}

	async function startJail() {
		const jail = page.jail;
		if (!jail || starting) return;
		starting = true;
		try {
			if (!(await sendPower(jail, 'start', hostname))) return;
			void page.refresh();
			for (let attempt = 0; attempt < 30 && offline && !controller.signal.aborted; attempt++) {
				await new Promise((resolve) => setTimeout(resolve, 2000));
				await refresh(true);
			}
		} finally {
			if (!controller.signal.aborted) starting = false;
		}
	}

	function recheck() {
		if (!applying && !running && !expired && document.visibilityState === 'visible') {
			void refresh(true);
		}
	}

	onMount(() => {
		void refresh();
		return () => controller.abort();
	});

	useInterval(2000, {
		callback: () => {
			now = Date.now();
			if (!applying && !unavailable && (running || !logsDone) && !document.hidden) {
				void refresh();
			}
		}
	});

	async function apply() {
		if (!job?.plan || applyBlock || loading || applying) return;
		const wanted = snapshot;
		applying = true;
		try {
			await refresh(true);
			if (applyBlock || controller.signal.aborted || !job?.plan) return;
			if (wanted && !snapshotSupported) {
				toast.error(packageReason('package_snapshot_coverage_incomplete'), {
					position: 'bottom-center'
				});
				return;
			}
			const result = await startPackageOperation(
				ctId,
				'upgrade',
				{ planId: job.plan.id, snapshot: wanted, acknowledge: acknowledged },
				options()
			);
			if (controller.signal.aborted) return;
			if (isAPIResponse(result)) {
				toast.error(packageReason(result.message), { position: 'bottom-center' });
				return;
			}
			current = result.taskId;
			job = result;
			logs = '';
			offset = 0;
			logsDone = false;
			logError = '';
			acknowledged = false;
			void onChanged();
		} catch (cause) {
			if (!isRequestCancellation(cause)) {
				toast.error('The upgrade couldn’t be started.', { position: 'bottom-center' });
			}
		} finally {
			applying = false;
		}
	}

	async function cancel() {
		if (!job || cancelling) return;
		cancelling = true;
		try {
			const result = await cancelPackageJob(ctId, job.taskId, options());
			if (isAPIResponse(result) && !controller.signal.aborted) {
				toast.error(packageReason(result.message), { position: 'bottom-center' });
				cancelling = false;
			}
		} catch (cause) {
			cancelling = false;
			if (!isRequestCancellation(cause)) {
				toast.error('The job couldn’t be stopped.', { position: 'bottom-center' });
			}
		}
	}

	function when(value: string | null | undefined): string {
		return value ? format(new Date(value), 'MMM d, yyyy, HH:mm') : '';
	}

	function capital(value: string): string {
		return value.charAt(0).toUpperCase() + value.slice(1);
	}
</script>

<svelte:window onfocus={recheck} />
<svelte:document onvisibilitychange={recheck} />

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
					{jobTitle(job)}
				</Dialog.Title>
				<Dialog.Description class="text-muted-foreground text-xs">
					Job {current}{job?.finishedAt ? ` · Finished ${when(job.finishedAt)}` : ''}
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
						class="flex items-center gap-2 font-medium {failed ? 'text-destructive' : ''}"
						role="status"
						aria-live="polite"
					>
						<span
							class="size-4 shrink-0 {running
								? 'icon-[lucide--loader-circle] animate-spin'
								: failed
									? 'icon-[lucide--circle-alert]'
									: job?.audit?.packages.length
										? 'icon-[lucide--shield-alert] text-amber-600 dark:text-amber-400'
										: 'icon-[lucide--circle-check] text-emerald-600 dark:text-emerald-400'}"
							aria-hidden="true"
						></span>
						{status}
					</p>
					{#if emptyPreview}
						<p class="text-muted-foreground text-xs">
							Application upgrades leave out locked and base system packages.{system
								? ''
								: ' Use Preview System Upgrade for the base system.'}
						</p>
					{:else if job?.status === 'success' && job.action === 'pkg-check-updates'}
						<p class="text-muted-foreground text-xs">
							The package list now shows the versions you can upgrade to. Nothing was changed.
						</p>
					{:else if job?.status === 'success' && job.action === 'pkg-upgrade'}
						<p class="text-muted-foreground text-xs">
							{system
								? 'Check for configuration changes, then restart the jail.'
								: 'Read the package messages below and restart services that need it.'}
						</p>
					{:else if !failed && changes.length > 0}
						<p class="text-muted-foreground text-xs">
							{#if system}
								The FreeBSD {job?.plan?.system?.release ?? ''} userland and its base dependencies only.
								Kernel, boot, package manager and application changes are left out.
							{:else if job?.plan?.selection.length === 1 && ['pkg', 'pkg-devel'].includes(job.plan.selection[0])}
								pkg has to be upgraded on its own first. Upgrade it, then preview the rest again.
							{:else}
								Includes every dependency change, removal and downgrade.
							{/if}
						</p>
					{/if}
				</div>

				{#if error}
					<p class="text-destructive" role="alert">{error}</p>
				{/if}

				{#if job?.error && !emptyPreview}
					<div
						class="border-destructive/30 text-destructive space-y-1 rounded-md border px-3 py-2.5"
						role="alert"
					>
						<p>{packageReason(job.error)}</p>
						{#if job.action === 'pkg-upgrade'}
							<p class="text-xs">
								Some packages may have changed. Check the output and the package list before trying
								again.
							</p>
						{/if}
					</div>
				{/if}

				{#if job?.snapshotId}
					<p class="text-muted-foreground text-xs">
						A snapshot was taken first (#{job.snapshotId}). You can roll back to it in Snapshots.
					</p>
				{/if}

				{#if job?.status === 'success' && job.action === 'pkg-upgrade' && !job.audit}
					<p class="text-destructive">
						The upgrade finished, but the follow-up audit didn’t run. See the command output.
					</p>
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
					{#if job?.plan?.transaction.download || job?.plan?.transaction.space}
						<p class="text-muted-foreground text-xs">
							{[job.plan.transaction.download, job.plan.transaction.space]
								.filter(Boolean)
								.join(' ')}
						</p>
					{/if}
				{:else if job?.status === 'success' && job.action === 'pkg-preview' && job.plan?.selection.length}
					<p class="text-muted-foreground text-xs">
						Already up to date: {job.plan.selection.join(', ')}
					</p>
				{/if}

				{#if previewReady && !running}
					<div class="space-y-2 border-t pt-4">
						{#if expired}
							<p class="text-destructive text-sm" role="alert">
								This preview has expired. Create a new one to continue.
							</p>
						{:else if offline}
							<div
								class="flex flex-wrap items-center gap-3 rounded-md border px-3 py-2.5"
								role="status"
							>
								<span
									class="icon-[lucide--circle-pause] text-muted-foreground size-4 shrink-0"
									aria-hidden="true"
								></span>
								<p
									class="min-w-0 flex-1 text-sm sm:truncate"
									title="{page.jail?.name ??
										'The jail'} is stopped. Upgrades run inside the jail, so start it to apply this preview."
								>
									<span class="font-medium">{page.jail?.name ?? 'The jail'}</span> is stopped. Upgrades
									run inside the jail, so start it to apply this preview.
								</p>
								{#if starting}
									<Button variant="outline" class="h-9 gap-2" disabled>
										<span
											class="icon-[lucide--loader-circle] size-4 animate-spin"
											aria-hidden="true"
										></span>
										Starting…
									</Button>
								{:else}
									<BlockedButton
										label="Start Jail"
										icon="icon-[lucide--play]"
										variant="outline"
										reason={allowed('Guest.PowerMgmt', `/jail/${ctId}`)
											? ''
											: 'You can’t start this jail'}
										onclick={() => void startJail()}
									/>
								{/if}
							</div>
						{:else if readyReason && !ready}
							<p class="text-muted-foreground text-sm">{readyReason}</p>
						{/if}
						<div class="grid gap-2 sm:grid-cols-2">
							<Toggle
								id="package-{current}-snapshot"
								label="Take a Snapshot First"
								help="Snapshot the jail before anything changes, so you can roll back from Snapshots."
								checked={snapshot}
								disabled={applying}
								blocked={snapshotSupported
									? ''
									: ready
										? 'A snapshot can’t cover this jail’s storage layout'
										: readyReason}
								onChange={(value) => (snapshot = value)}
							/>
							{#if needsAck}
								<Toggle
									id="package-{current}-acknowledge"
									label={system ? 'I Understand the Impact' : 'Allow Removals and Downgrades'}
									help={system
										? 'System upgrades replace the jail’s FreeBSD userland. Services may need a restart afterwards.'
										: 'This preview removes or downgrades some packages. Check the list above first.'}
									checked={acknowledged}
									disabled={applying}
									onChange={(value) => (acknowledged = value)}
								/>
							{/if}
						</div>
					</div>
				{/if}

				{#if job?.audit}
					<div class="space-y-2 {changes.length ? 'border-t pt-4' : ''}">
						{#if findings.length > 0}
							{#if job.action !== 'pkg-audit'}
								<p class="font-medium">Vulnerabilities Found</p>
							{/if}
							<ul class="divide-y rounded-md border">
								{#each findings as finding, index (index)}
									{@const url = safeAdvisoryURL(finding.url)}
									<li class="grid gap-1 px-3 py-2.5">
										<p class="flex flex-wrap items-baseline gap-x-2">
											<span class="font-medium">{finding.name}</span>
											<span class="text-muted-foreground font-mono text-xs">{finding.version}</span>
										</p>
										<p class="leading-relaxed">{finding.description}</p>
										<p class="text-muted-foreground text-xs break-all">
											{#if url}
												<a
													class="underline underline-offset-2"
													href={url}
													target="_blank"
													rel="noopener noreferrer">{finding.id}</a
												>
											{:else}
												{finding.id}
											{/if}
											{#if finding.cves.length}· {finding.cves.join(', ')}{/if}
										</p>
									</li>
								{/each}
							</ul>
						{:else if job.action !== 'pkg-audit'}
							<p>No known vulnerabilities.</p>
						{/if}
						<p class="text-muted-foreground text-xs">
							Covers installed packages only{job.audit.databaseAt
								? `, using advisories from ${when(job.audit.databaseAt)}`
								: ''}. It isn’t a full base system or kernel check.
						</p>
					</div>
				{/if}

				{#if logs || logError}
					<details class="border-t pt-4">
						<summary class="text-muted-foreground cursor-pointer text-xs font-medium select-none">
							Command Output
						</summary>
						<div class="mt-3 space-y-2">
							{#if logs}
								<pre
									class="bg-muted/30 max-h-64 overflow-auto rounded-md border p-3 font-mono text-xs leading-5 break-all whitespace-pre-wrap">{logs}</pre>
							{/if}
							{#if logError}<p class="text-destructive text-xs">{logError}</p>{/if}
						</div>
					</details>
				{/if}
			</div>
		</ScrollArea>
		{#if cancellable || previewReady}
			<div class="flex shrink-0 justify-end gap-2 border-t p-4">
				{#if cancellable}
					<Button variant="outline" disabled={cancelling} onclick={() => void cancel()}>
						{cancelling ? 'Stopping…' : 'Stop'}
					</Button>
				{:else if applyBlock}
					<Tooltip.Root delayDuration={300}>
						<Tooltip.Trigger>
							{#snippet child({ props })}
								<Button {...props} class="cursor-help opacity-50" aria-disabled="true">
									{system ? 'Upgrade the System' : 'Upgrade'}
									<span class="sr-only">: {applyBlock}</span>
								</Button>
							{/snippet}
						</Tooltip.Trigger>
						<Tooltip.Content side="top" class="z-60 max-w-64 text-left text-pretty">
							{applyBlock}
						</Tooltip.Content>
					</Tooltip.Root>
				{:else}
					<Button class="gap-2" disabled={applying || loading} onclick={() => void apply()}>
						{#if applying}
							<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
							></span>
							Starting…
						{:else}
							{system ? 'Upgrade the System' : 'Upgrade'}
						{/if}
					</Button>
				{/if}
			</div>
		{/if}
	</Dialog.Content>
</Dialog.Root>
