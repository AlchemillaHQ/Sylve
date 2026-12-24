<script lang="ts">
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Alert, AlertDescription, AlertTitle } from '$lib/components/ui/alert/index.js';
	import { Progress } from '$lib/components/ui/progress/index.js';
	import * as Accordion from '$lib/components/ui/accordion/index.js';
	import { getNodesResult } from '$lib/api/cluster/cluster';
	import {
		migrateVM,
		migrateJail,
		migrateContainer,
		validateMigration,
		cancelMigration
	} from '$lib/api/migration';
	import { formatMigrationReason, formatMigrationReasons } from '$lib/utils/migration-messages';
	import type { ClusterNode } from '$lib/types/cluster/cluster';
	import type { ValidateResult } from '$lib/types/migration';
	import type { LifecycleTask } from '$lib/types/task/lifecycle';
	import { getRecentLifecycleTasks } from '$lib/api/task/lifecycle';
	import { isAPIResponse } from '$lib/utils/http';
	import { onMount } from 'svelte';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import { sleep } from '$lib/utils';
	import { watch } from 'runed';
	import SpanWithIcon from '../SpanWithIcon.svelte';
	import SimpleSelect from '../SimpleSelect.svelte';
	import { toast } from 'svelte-sonner';
	import { isDemoMode } from '$lib/demo/runtime';

	let {
		open = $bindable(false),
		guestType,
		guestId,
		guestName = '',
		taskGuestId,
		guestLabel,
		notice = '',
		node,
		sourceNodeUuid = '',
		onSuccess = () => {}
	}: {
		open: boolean;
		guestType: 'vm' | 'jail' | 'container';
		guestId: number;
		guestName?: string;
		taskGuestId?: number;
		guestLabel?: string;
		notice?: string;
		node: string;
		sourceNodeUuid?: string;
		onSuccess?: (targetHostname: string) => void;
	} = $props();

	let migrationGuestId = $state(0);
	let pollGuestId = $derived(migrationGuestId || taskGuestId || guestId);

	const PHASE_ORDER = [
		'preflight',
		'initial_replication',
		'stop_source',
		'final_sync',
		'ownership_transfer',
		'start_target',
		'policy_adjustment',
		'cleanup_source',
		'finalize'
	] as const;

	const PHASE_LABELS: Record<string, string> = {
		preflight: 'Preflight check',
		initial_replication: 'Initial replication',
		stop_source: 'Stop source',
		final_sync: 'Final sync',
		ownership_transfer: 'Transfer ownership',
		start_target: 'Start on target',
		policy_adjustment: 'Policy adjustment',
		cleanup_source: 'Cleanup source',
		finalize: 'Finalize'
	};

	function notifyMigrationWarnings(warnings: unknown) {
		if (!Array.isArray(warnings) || warnings.length === 0) return;
		const formatted = warnings
			.filter((w): w is string => typeof w === 'string')
			.map(formatMigrationReason)
			.join(' ');
		if (!formatted) return;
		toast.warning(`Migration completed with warnings: ${formatted}`, {
			position: 'bottom-center',
			duration: 10000
		});
	}

	function formatDetail(s: string): string {
		return s.replace(/_/g, ' ').replace(/replicating_dataset:/, 'Replicating: ');
	}

	function resolveSourceNodeUuid(clusterNodes: ClusterNode[]): string {
		const sourceHostname = node.trim().toLowerCase();
		return (
			clusterNodes.find((candidate) => candidate.hostname.trim().toLowerCase() === sourceHostname)
				?.nodeUUID || sourceNodeUuid.trim()
		);
	}

	function migrationTargetNodes(clusterNodes: ClusterNode[]): ClusterNode[] {
		const sourceHostname = node.trim().toLowerCase();
		const sourceUuid = resolveSourceNodeUuid(clusterNodes);
		return clusterNodes.filter(
			(candidate) =>
				candidate.nodeUUID !== '' &&
				candidate.status === 'online' &&
				!candidate.maintenance &&
				candidate.nodeUUID !== sourceUuid &&
				candidate.hostname.trim().toLowerCase() !== sourceHostname
		);
	}

	let clusterNodes = $state.raw<ClusterNode[]>([]);
	let nodes = $derived.by(() => migrationTargetNodes(clusterNodes));
	let selectedNodeUuid = $state('');
	let validation = $state<ValidateResult | null>(null);
	let loading = $state(false);
	let validating = $state(false);
	let error = $state('');
	let migrationTaskId = $state<number | null>(null);
	let pollingInterval = $state<ReturnType<typeof setInterval> | null>(null);
	let migrationStatus = $state<string>('');
	let migrating = $state(false);
	let currentPhase = $state('');
	let targetHostname = $state('');
	let sourceNode = $state('');
	let cancellationRequested = $state(false);
	let validationRequestGeneration = 0;

	// Pools the guest's datasets live on, the selected node's usable pools, and
	// the user's choice of target pool for a source pool.
	let guestPools = $state.raw<string[]>([]);
	let targetNodePools = $state.raw<string[]>([]);
	let targetPools = $state<Record<string, string>>({});
	let showPoolMapping = $derived(
		guestPools.length > 0 &&
			targetNodePools.length > 0 &&
			(Object.keys(targetPools).length > 0 ||
				guestPools.some((pool) => !targetNodePools.includes(pool)))
	);

	function targetPoolFor(pool: string): string {
		return targetPools[pool] ?? (targetNodePools.includes(pool) ? pool : '');
	}

	// Gives each pool the target lacks a target pool nothing else uses, or
	// merges it into the first one when none is left, so the usual case needs
	// no choice. The picker still shows it and can change it.
	function defaultMissingPools(): boolean {
		const used = guestPools.map(targetPoolFor).filter(Boolean);
		const next = { ...targetPools };
		let changed = false;
		for (const pool of guestPools) {
			if (targetPoolFor(pool)) continue;
			const free = targetNodePools.find((target) => !used.includes(target)) ?? targetNodePools[0];
			if (!free) continue;
			next[pool] = free;
			used.push(free);
			changed = true;
		}
		if (changed) targetPools = next;
		return changed;
	}

	function cancellationAvailableInCurrentPhase(): boolean {
		return (
			currentPhase === '' || currentPhase === 'preflight' || currentPhase === 'initial_replication'
		);
	}

	function migrationHasTerminalStatus(): boolean {
		return (
			migrationStatus === 'Migration completed successfully' ||
			migrationStatus === 'Migration failed' ||
			migrationStatus === 'Migration cancelled'
		);
	}

	function isConfirmedCancellation(task: LifecycleTask): boolean {
		return (
			task.status === 'failed' &&
			(task.error === 'cancelled_by_user' || task.message === 'migration_cancelled')
		);
	}

	function handleConfirmedCancellation() {
		stopPolling();
		cancellationRequested = true;
		migrationStatus = 'Migration cancelled';
		error = '';
		setTimeout(() => {
			open = false;
			resetState();
		}, 2000);
	}

	watch(
		() => open,
		(o) => {
			if (o) {
				resumeExistingMigration();
			} else if (migrating) {
				stopPolling();
			} else {
				resetState();
			}
		}
	);

	async function resumeExistingMigration() {
		if (pollingInterval) return;

		const freshNodes = await getNodesResult();
		const onlineNodes: ClusterNode[] = !isAPIResponse(freshNodes) ? freshNodes : [];
		clusterNodes = onlineNodes;
		const currentSourceNodeUuid = resolveSourceNodeUuid(onlineNodes);

		// Try the current node first, then all other online cluster nodes.
		const candidates = [node];
		for (const n of onlineNodes) {
			if (n.hostname) {
				const isSelf =
					n.nodeUUID === currentSourceNodeUuid ||
					n.hostname.trim().toLowerCase() === node.trim().toLowerCase();
				if (!isSelf) {
					candidates.push(n.hostname);
				}
			}
		}

		for (const hostname of candidates) {
			const tasks = await getRecentLifecycleTasks(10, guestType, pollGuestId, hostname);
			if (!tasks || isAPIResponse(tasks) || !Array.isArray(tasks) || tasks.length === 0) {
				continue;
			}

			// For completed migrations on this node, redirect immediately.
			const doneTask = tasks.find(
				(t) => t.action === 'migrate' && t.status === 'success' && t.id === migrationTaskId
			);

			if (doneTask && hostname === node) {
				let th = '';
				let doneWarnings: unknown;
				try {
					if (doneTask.payload) {
						const p = JSON.parse(doneTask.payload);
						if (p.targetNodeUuid) {
							const n = onlineNodes.find((x) => x.nodeUUID === p.targetNodeUuid);
							if (n) th = n.hostname || '';
						}
						doneWarnings = p.warnings;
					}
				} catch {
					/* ignore */
				}
				if (th) {
					open = false;
					notifyMigrationWarnings(doneWarnings);
					onSuccess(th);
					return;
				}
			}

			const cancelledTask = tasks.find(
				(t) => t.action === 'migrate' && t.id === migrationTaskId && isConfirmedCancellation(t)
			);
			if (cancelledTask) {
				sourceNode = hostname;
				migrating = true;
				handleConfirmedCancellation();
				return;
			}

			// For in-progress migrations, resume the progress view.
			const activeTask = tasks.find(
				(t) => t.action === 'migrate' && (t.status === 'queued' || t.status === 'running')
			);
			if (activeTask) {
				migrationTaskId = activeTask.id;
				sourceNode = hostname;
				cancellationRequested =
					activeTask.overrideRequested || activeTask.message === 'cancellation_requested';

				// Resolve target hostname from payload for post-migration redirect
				try {
					if (activeTask.payload && !targetHostname) {
						const p = JSON.parse(activeTask.payload);
						if (p.targetNodeUuid) {
							const n = onlineNodes.find((x) => x.nodeUUID === p.targetNodeUuid);
							if (n) targetHostname = n.hostname || '';
						}
					}
				} catch {
					/* ignore */
				}

				migrating = true;
				startPolling();
				return;
			}
		}
	}

	onMount(async () => {
		const result = await getNodesResult();
		if (!isAPIResponse(result)) {
			clusterNodes = result;
		}
	});

	async function onTargetSelect(nodeUuid: string) {
		if (nodeUuid === selectedNodeUuid && validating) return;
		if (nodeUuid !== selectedNodeUuid) {
			guestPools = [];
			targetNodePools = [];
			targetPools = {};
		}
		selectedNodeUuid = nodeUuid;
		await runValidation(isDemoMode ? 450 : 1500);
	}

	async function onTargetPoolSelect(sourcePool: string, targetPool: string) {
		targetPools = { ...targetPools, [sourcePool]: targetPool };
		await runValidation(0);
	}

	async function runValidation(delay: number) {
		const requestGeneration = ++validationRequestGeneration;
		const nodeUuid = selectedNodeUuid;
		error = '';
		validation = null;
		validating = true;

		await sleep(delay);
		if (requestGeneration !== validationRequestGeneration || nodeUuid !== selectedNodeUuid) return;

		const result = await validateMigration(guestType, guestId, nodeUuid, targetPools, node);
		if (requestGeneration !== validationRequestGeneration || nodeUuid !== selectedNodeUuid) return;
		if (isAPIResponse(result)) {
			error = String(result.error || 'Validation failed');
		} else {
			guestPools = result.guestPools;
			targetNodePools = result.targetNodePools;
			if (defaultMissingPools()) {
				await runValidation(0);
				return;
			}
			validation = result;
		}
		validating = false;
	}

	async function doMigrate() {
		if (!selectedNodeUuid) return;

		loading = true;
		error = '';

		const selected = nodes.find((n) => n.nodeUUID === selectedNodeUuid);
		targetHostname = selected?.hostname || '';

		let result;
		if (guestType === 'vm') {
			result = await migrateVM(guestId, selectedNodeUuid, targetPools, node);
		} else if (guestType === 'container') {
			result = await migrateContainer(guestId, selectedNodeUuid, targetPools, node);
		} else {
			result = await migrateJail(guestId, selectedNodeUuid, targetPools, node);
		}

		if (isAPIResponse(result)) {
			error = String(result.error || result.message || 'Migration request failed');
			loading = false;
			return;
		}

		migrationGuestId = result.guestId;
		migrationTaskId = result.taskId;
		sourceNode = node;
		migrating = true;
		startPolling();
	}

	function startPolling() {
		stopPolling();
		pollingInterval = setInterval(pollMigrationStatus, isDemoMode ? 1200 : 3000);
		pollMigrationStatus();
	}

	function stopPolling() {
		if (pollingInterval) {
			clearInterval(pollingInterval);
			pollingInterval = null;
		}
	}

	async function pollMigrationStatus() {
		if (!migrationTaskId) return;

		const tasks = await getRecentLifecycleTasks(10, guestType, pollGuestId, sourceNode || node);
		if (!tasks || isAPIResponse(tasks) || !Array.isArray(tasks) || tasks.length === 0) {
			return;
		}

		const task = tasks.find((t) => t.id === migrationTaskId);
		if (!task) {
			return;
		}

		migrationStatus = task.message || task.status;
		cancellationRequested =
			cancellationRequested || task.overrideRequested || task.message === 'cancellation_requested';
		loading = false;

		// Parse phase from payload
		let polledWarnings: unknown;
		try {
			if (task.payload) {
				const payload = JSON.parse(task.payload);
				if (payload.phase) {
					currentPhase = payload.phase;
				}
				if (payload.targetNodeUuid && !targetHostname) {
					const target = nodes.find((n) => n.nodeUUID === payload.targetNodeUuid);
					if (target) targetHostname = target.hostname || '';
				}
				polledWarnings = payload.warnings;
			}
		} catch {
			// payload may not be valid JSON
		}

		if (task.status === 'success') {
			stopPolling();
			migrationStatus = 'Migration completed successfully';
			notifyMigrationWarnings(polledWarnings);
			setTimeout(() => {
				open = false;
				onSuccess(targetHostname);
				resetState();
			}, 2000);
		} else if (isConfirmedCancellation(task)) {
			handleConfirmedCancellation();
		} else if (task.status === 'failed') {
			stopPolling();
			migrationStatus = 'Migration failed';
			error = task.error ? formatMigrationReasons(task.error) : 'Migration failed';
		}
	}

	async function doCancelMigration() {
		if (!migrationTaskId || cancellationRequested || !cancellationAvailableInCurrentPhase()) return;

		const result = await cancelMigration(migrationTaskId, sourceNode || node);
		if (!result || result.status !== 'success') {
			const cancelError = String(result?.error || 'Cancel failed');
			error = cancelError.includes('cancel_not_allowed_in_current_phase')
				? 'Cancellation is no longer available because migration cutover has started.'
				: formatMigrationReason(cancelError);
		} else {
			cancellationRequested = true;
			migrationStatus = 'cancellation_requested';
			error = '';
		}
	}

	function resetState() {
		validationRequestGeneration++;
		selectedNodeUuid = '';
		validation = null;
		guestPools = [];
		targetNodePools = [];
		targetPools = {};
		loading = false;
		validating = false;
		error = '';
		migrationTaskId = null;
		migrationStatus = '';
		migrating = false;
		currentPhase = '';
		targetHostname = '';
		sourceNode = '';
		cancellationRequested = false;
		migrationGuestId = 0;
		stopPolling();
	}

	function parseProgressPercent(): number {
		const pctMatch = migrationStatus.match(/\((\d+)%\)/);
		return pctMatch ? parseInt(pctMatch[1], 10) : -1;
	}

	function phaseStatus(phase: string): 'done' | 'active' | 'pending' {
		const ci = PHASE_ORDER.indexOf(currentPhase as (typeof PHASE_ORDER)[number]);
		const pi = PHASE_ORDER.indexOf(phase as (typeof PHASE_ORDER)[number]);
		if (ci >= 0 && pi >= 0) {
			if (pi < ci) return 'done';
			if (pi === ci) return 'active';
		}
		return 'pending';
	}

	function phaseDetail(phase: string): string {
		if (phase === currentPhase) {
			const detail = migrationStatus || '';
			const colonIdx = detail.indexOf(':');
			if (colonIdx >= 0) {
				const after = detail.substring(colonIdx + 1);
				const pctIdx = after.indexOf('(');
				const dataset = formatDetail((pctIdx >= 0 ? after.substring(0, pctIdx) : after).trim());
				return detail.startsWith('catching_up:') ? `Catching up ${dataset}` : dataset;
			}
		}
		return '';
	}

	function guestTypeLabel(): string {
		if (guestLabel) return guestLabel;
		return { vm: 'VM', jail: 'Jail', container: 'Container' }[guestType];
	}

	function guestNoun(): string {
		if (guestLabel) return guestLabel;
		return { vm: 'VM', jail: 'jail', container: 'container' }[guestType];
	}

	function formatStatus(status: string): string {
		if (status === 'queued') return 'Queued';
		if (status === 'running') return 'Running';
		if (status === 'migration_starting') return 'Starting…';
		if (status === 'Migration completed successfully') return 'Finalizing…';
		if (status === 'Migration failed') return 'Failed';
		if (status === 'Migration cancelled') return 'Cancelled';
		const phaseMessages: Record<string, string> = {
			validating_migration_prerequisites: 'Validating prerequisites…',
			replicating_datasets_to_target: 'Replicating datasets…',
			revalidating_target_before_cutover: 'Revalidating target before cutover…',
			stopping_guest_on_source: 'Stopping guest on source…',
			performing_final_incremental_sync: 'Syncing final changes…',
			starting_guest_on_target: 'Starting guest on target…',
			importing_stopped_guest_on_target: 'Importing guest on target (kept stopped)…',
			adjusting_cluster_policies: 'Adjusting cluster policies…',
			cleaning_up_source_guest: 'Cleaning up source…',
			finalizing_migration: 'Finalizing…',
			migration_recovery_resuming: 'Resuming migration safely…',
			migration_recovery_pending: 'Waiting to retry the migration safely…',
			cancellation_requested: 'Cancellation requested…',
			migration_cancelled: 'Cancelled',
			migration_completed: 'Complete',
			migration_failed: 'Failed'
		};
		if (status in phaseMessages) return phaseMessages[status];
		return status;
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="sm:max-w-lg p-6" onInteractOutside={(e) => e.preventDefault()}>
		<Dialog.Header>
			<Dialog.Title class="flex items-center gap-2">
				<span class="icon-[mdi--swap-horizontal] h-5 w-5 text-primary"></span>
				<span>Migrate {guestName || `${guestTypeLabel()} ${guestId}`}</span>
			</Dialog.Title>
			<Dialog.Description>
				{migrating
					? 'Migration in progress. This dialog can be closed and will continue in the background.'
					: `Select which node to migrate this ${guestNoun()} to.`}
			</Dialog.Description>
		</Dialog.Header>

		{#if notice && !migrating}
			<p class="text-muted-foreground text-xs">{notice}</p>
		{/if}

		{#if !migrating && guestType === 'vm'}
			<div class="rounded-md border bg-muted/10 px-4">
				<Accordion.Root type="single">
					<Accordion.Item value="migration-info" class="border-b-0">
						<Accordion.Trigger
							class="py-2 text-[13px] text-muted-foreground hover:no-underline px-0"
						>
							<span class="icon-[mdi--information-outline] mr-1.5 h-3.5 w-3.5 shrink-0 leading-none"
							></span>
							<span>This is <b>not</b> live migration</span>
						</Accordion.Trigger>
						<Accordion.Content class="pb-3 text-xs text-muted-foreground/80 leading-relaxed">
							<p class="text-justify">
								The VM will be <strong>stopped</strong> on the source node, its datasets transferred
								over the network, and then
								<strong>started</strong> on the target node. There will be a brief downtime during the
								transfer.
							</p>
							<p class="mt-2 text-justify">
								Live migration is under active development.
								<a
									href="https://freebsdfoundation.org/donate/"
									target="_blank"
									class="underline hover:text-primary transition-colors"
								>
									Donate to the FreeBSD Foundation
								</a>
								to help fund work like this.
							</p>
						</Accordion.Content>
					</Accordion.Item>
				</Accordion.Root>
			</div>
		{/if}

		{#if migrating}
			<ScrollArea orientation="vertical" class="h-[40vh] max-h-80">
				<div class="space-y-4 pr-1">
					<div class="space-y-1.5 rounded-md border p-4">
						{#each PHASE_ORDER as phase (phase)}
							{@const status = phaseStatus(phase)}
							{@const detail = phaseDetail(phase)}
							<div class="flex items-center gap-2 text-sm">
								{#if status === 'done'}
									<span class="icon-[mdi--check-circle] h-4 w-4 shrink-0 text-green-500"></span>
									<span class="text-muted-foreground">{PHASE_LABELS[phase]}</span>
								{:else if status === 'active'}
									<span class="icon-[mdi--loading] h-4 w-4 shrink-0 animate-spin text-primary"
									></span>
									<span class="font-medium">{PHASE_LABELS[phase]}</span>
									{#if detail}
										<span class="text-xs text-muted-foreground">({detail})</span>
									{/if}
								{:else}
									<span class="icon-[mdi--circle-outline] h-4 w-4 shrink-0 text-muted-foreground"
									></span>
									<span class="text-muted-foreground/60">{PHASE_LABELS[phase]}</span>
								{/if}
							</div>
						{/each}
					</div>

					{#if parseProgressPercent() >= 0}
						<div class="space-y-1">
							<div class="flex items-center gap-2">
								<Progress value={parseProgressPercent()} max={100} class="flex-1" />
								<span class="text-xs font-medium tabular-nums">{parseProgressPercent()}%</span>
							</div>
						</div>
					{:else if currentPhase === 'initial_replication' || currentPhase === 'final_sync'}
						<div class="space-y-1">
							<div class="flex items-center gap-2">
								<div class="h-2 flex-1 rounded-full bg-primary/20">
									<div class="h-2 animate-pulse rounded-full bg-primary" style="width: 25%"></div>
								</div>
								<span class="text-xs tabular-nums text-muted-foreground">...</span>
							</div>
						</div>
					{/if}

					{#if migrationStatus && parseProgressPercent() < 0 && (cancellationRequested || (currentPhase !== 'initial_replication' && currentPhase !== 'final_sync'))}
						<p class="text-center text-xs text-muted-foreground">
							{formatStatus(migrationStatus)}
						</p>
					{/if}

					{#if error}
						<Alert variant="destructive">
							<AlertTitle>Error</AlertTitle>
							<AlertDescription>{error}</AlertDescription>
						</Alert>
					{/if}
				</div>
			</ScrollArea>
			<Dialog.Footer>
				{#if cancellationAvailableInCurrentPhase() && !migrationHasTerminalStatus()}
					<Button
						variant="destructive"
						onclick={doCancelMigration}
						size="sm"
						disabled={cancellationRequested}
					>
						{cancellationRequested ? 'Cancellation requested…' : 'Cancel Migration'}
					</Button>
				{/if}
			</Dialog.Footer>
		{:else}
			<ScrollArea orientation="vertical" class="h-[60vh] max-h-[36rem]">
				<div class="pr-1">
					<div class="divide-y rounded-md border">
						{#each nodes as n (n)}
							{@const isSelected = selectedNodeUuid === n.nodeUUID}
							<button
								type="button"
								class="hover:bg-accent flex w-full items-center gap-3 px-4 py-3 text-left text-sm transition-colors {isSelected
									? 'bg-accent'
									: ''}"
								onclick={() => onTargetSelect(n.nodeUUID)}
							>
								<span class="icon-[mdi--server] h-4 w-4 shrink-0 text-muted-foreground"></span>
								<div class="min-w-0 flex-1">
									<div class="font-medium">{n.hostname || 'Unknown'}</div>
									<div class="text-xs text-muted-foreground">
										{n.cpu} CPU cores &middot; {Math.round(n.memory / 1024 / 1024 / 1024)} GB RAM
									</div>
								</div>
								{#if isSelected}
									<span class="icon-[mdi--check-circle] h-5 w-5 shrink-0 text-primary"></span>
								{:else}
									<span class="h-5 w-5 shrink-0"></span>
								{/if}
							</button>
						{/each}

						{#if nodes.length === 0}
							<div class="px-4 py-8 text-center text-sm text-muted-foreground">
								No other online nodes available in the cluster.
							</div>
						{/if}
					</div>

					<div class="space-y-2 pt-2">
						{#if showPoolMapping}
							<div class="space-y-2 rounded-md border p-3">
								<p class="text-xs text-muted-foreground">
									Choose the target node pool for each pool this {guestNoun()} uses.
								</p>
								<div class="grid grid-cols-[auto_auto_1fr] items-center gap-2 text-sm">
									{#each guestPools as pool (pool)}
										<span class="max-w-40 truncate font-medium" title={pool}>{pool}</span>
										<span class="icon-[mdi--arrow-right] h-4 w-4 text-muted-foreground"></span>
										<SimpleSelect
											options={targetNodePools.map((target) => ({ value: target, label: target }))}
											value={targetPoolFor(pool)}
											placeholder="Choose a pool"
											disabled={validating}
											onChange={(target) => onTargetPoolSelect(pool, target)}
										/>
									{/each}
								</div>
							</div>
						{/if}

						{#if validating}
							<Alert>
								<AlertDescription class="flex items-center justify-center gap-2 text-base">
									<span class="icon-[mdi--loading] h-5 w-5 animate-spin"></span>
									<span>Validating...</span>
								</AlertDescription>
							</Alert>
						{:else if !validation && !error}
							<div class="h-5"></div>
						{/if}

						{#if validation && !validation.allowed}
							<Alert variant="destructive">
								<AlertTitle>Migration not allowed</AlertTitle>
								<AlertDescription>
									<ul class="list-inside list-disc space-y-0.5">
										{#each validation.reasons as reason (reason)}
											<li>{formatMigrationReason(reason)}</li>
										{/each}
									</ul>
								</AlertDescription>
							</Alert>
						{/if}

						{#if validation && validation.allowed}
							<Alert>
								<AlertTitle class="text-green-600 dark:text-green-400">
									<SpanWithIcon
										icon="icon-[lets-icons--check-fill]"
										size="w-4 h-4"
										gap="gap-1"
										title="Ready to migrate"
									/>
								</AlertTitle>
								<AlertDescription class="text-green-600/80 dark:text-green-400/80">
									Target node is valid for migration.
								</AlertDescription>
							</Alert>
						{/if}

						{#if validation && validation.allowed && validation.warnings && validation.warnings.length > 0}
							<Alert>
								<AlertTitle class="text-yellow-600 dark:text-yellow-400">⚠ Warnings</AlertTitle>
								<AlertDescription>
									<ul
										class="list-inside list-disc space-y-0.5 text-yellow-700 dark:text-yellow-300"
									>
										{#each validation.warnings as warning (warning)}
											<li>{formatMigrationReason(warning)}</li>
										{/each}
									</ul>
								</AlertDescription>
							</Alert>
						{/if}

						{#if error}
							<Alert variant="destructive">
								<AlertTitle>Error</AlertTitle>
								<AlertDescription>{error}</AlertDescription>
							</Alert>
						{/if}
					</div>
				</div>
			</ScrollArea>

			<Dialog.Footer>
				<Button
					onclick={doMigrate}
					disabled={!selectedNodeUuid || !validation?.allowed || loading}
					size="sm"
				>
					{#if loading}
						<SpanWithIcon
							icon="line-md--loading-loop"
							size="h-4 w-4"
							gap="gap-1"
							title="Migrating..."
						/>
					{:else}
						<SpanWithIcon
							icon="icon-[mdi--swap-horizontal]"
							size="h-4 w-4"
							gap="gap-1"
							title="Migrate"
						/>
					{/if}
				</Button>
			</Dialog.Footer>
		{/if}
	</Dialog.Content>
</Dialog.Root>
