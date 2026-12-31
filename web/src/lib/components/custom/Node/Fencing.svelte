<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { startFencingTest, takeOverWatchdogd } from '$lib/api/system/fencing';
	import AlertDialog from '$lib/components/custom/Dialog/Alert.svelte';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import * as Table from '$lib/components/ui/table/index.js';
	import type { FencingStatus } from '$lib/types/system/fencing';
	import { handleAPIError, isAPIResponse } from '$lib/utils/http';
	import {
		fenceModeLabel,
		fenceReason,
		fenceSeconds,
		fenceStateLabel
	} from '$lib/utils/system/fencing.svelte';
	import { toast } from 'svelte-sonner';

	let {
		open = $bindable(false),
		status,
		onChanged
	}: {
		open: boolean;
		status: FencingStatus;
		onChanged: () => void;
	} = $props();

	let confirmTest = $state(false);
	let busy = $state(false);

	let testBlock = $derived.by(() => {
		if (!status.enabled) return 'Fencing only runs on clustered nodes.';
		if (status.mode === 'none') return 'Fencing is unavailable on this node.';
		if (status.armed) return 'The watchdog is armed for running guests.';
		if (!status.inMaintenance) return 'Put the node in maintenance first.';
		if (status.testPending) return 'A test is already running.';
		return '';
	});

	let lastTest = $derived.by(() => {
		const test = status.lastTest;
		if (!test) return 'Never';
		const when = new Date(test.checkedAt || test.startedAt).toLocaleString();
		switch (test.result) {
			case 'passed':
				return `Passed on ${test.kernel} (${when})`;
			case 'failed':
				return `Failed: the node did not reset (${when})`;
			default:
				return `Running since ${new Date(test.startedAt).toLocaleString()}`;
		}
	});

	async function takeOver() {
		busy = true;
		const result = await takeOverWatchdogd();
		busy = false;
		if (isAPIResponse(result) && result.status === 'error') {
			handleAPIError(result);
			toast.error("Couldn't take over from watchdogd", { position: 'bottom-center' });
			return;
		}
		toast.success('watchdogd stopped and disabled', { position: 'bottom-center' });
		onChanged();
	}

	async function runTest() {
		busy = true;
		const result = await startFencingTest();
		busy = false;
		confirmTest = false;
		if (isAPIResponse(result) && result.status === 'error') {
			handleAPIError(result);
			toast.error("Couldn't start the fencing test", { position: 'bottom-center' });
			return;
		}
		toast.success('Fencing test started: the node resets within about 10 seconds', {
			position: 'bottom-center'
		});
		onChanged();
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="w-[90%] overflow-hidden p-6 lg:max-w-xl">
		<Dialog.Header>
			<Dialog.Title>Fencing</Dialog.Title>
			<Dialog.Description>
				The watchdog resets this node if Sylve loses its lease and can't stop the guests that use
				Auto (force) failover, so another node can safely start them.
			</Dialog.Description>
		</Dialog.Header>

		<Table.Root class="w-full">
			<Table.Body>
				<Table.Row>
					<Table.Cell>Mode</Table.Cell>
					<Table.Cell>
						{fenceModeLabel(status.mode, status.drivers)}
						{#if status.unproven}
							<span class="text-muted-foreground text-xs">(untested hardware)</span>
						{/if}
					</Table.Cell>
				</Table.Row>
				<Table.Row>
					<Table.Cell>State</Table.Cell>
					<Table.Cell>{fenceStateLabel(status.armed ? 'armed' : status.state)}</Table.Cell>
				</Table.Row>
				{#if status.reason}
					<Table.Row>
						<Table.Cell>Why</Table.Cell>
						<Table.Cell class="whitespace-normal">{fenceReason(status.reason)}</Table.Cell>
					</Table.Row>
				{/if}
				<Table.Row>
					<Table.Cell>Reset Time</Table.Cell>
					<Table.Cell>{status.effectiveMs ? fenceSeconds(status.effectiveMs) : '—'}</Table.Cell>
				</Table.Row>
				<Table.Row>
					<Table.Cell>Kernel</Table.Cell>
					<Table.Cell>
						{status.kernel || '—'}
						{#if status.kernel && !status.tested}
							<span class="text-muted-foreground text-xs">(not tested)</span>
						{/if}
					</Table.Cell>
				</Table.Row>
				<Table.Row>
					<Table.Cell>Panic Settings</Table.Cell>
					<Table.Cell class="whitespace-normal">
						debugger_on_panic={status.debuggerOnPanic}, panic_reboot_wait_time={status.panicRebootWait}
					</Table.Cell>
				</Table.Row>
				<Table.Row>
					<Table.Cell>Helper</Table.Cell>
					<Table.Cell>
						{status.helperPid ? `pid ${status.helperPid}` : 'not running'}
						{#if status.helperPid && !status.memlocked}
							<span class="text-muted-foreground text-xs">(memory not locked)</span>
						{/if}
					</Table.Cell>
				</Table.Row>
				<Table.Row>
					<Table.Cell>Last Test</Table.Cell>
					<Table.Cell class="whitespace-normal">{lastTest}</Table.Cell>
				</Table.Row>
			</Table.Body>
		</Table.Root>

		{#if status.lastError}
			<p class="text-xs text-amber-500">{status.lastError}</p>
		{/if}

		<Dialog.Footer class="flex flex-wrap justify-end gap-2">
			{#if status.watchdogdRunning}
				<Button size="sm" variant="outline" disabled={busy} onclick={takeOver}>
					Stop watchdogd and Use Fencing
				</Button>
			{/if}
			<Button
				size="sm"
				variant="outline"
				disabled={busy || testBlock !== ''}
				title={testBlock || undefined}
				onclick={() => (confirmTest = true)}
			>
				Test Fencing
			</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>

<AlertDialog
	open={confirmTest}
	title="Test fencing?"
	description="The node panics and reboots within about 10 seconds. Sylve records the result when it starts again. Make sure nothing else on this node needs to stay up."
	confirmLabel="Reset This Node"
	loading={busy}
	actions={{ onConfirm: runTest, onCancel: () => (confirmTest = false) }}
/>
