<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { forceResetCluster, refreshClusterAfterLifecycleChange } from '$lib/api/cluster/cluster';
	import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import { connection, planClusterLeaveRestart } from '$lib/stores/api.svelte';
	import { getClusterLeaveErrorMessage } from '$lib/utils/cluster';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { errorDetail } from './cluster';

	let {
		nodeId,
		onClose,
		onRestart
	}: { nodeId: string; onClose: () => void; onRestart: () => void } = $props();

	const id = $props.id();
	const target = untrack(() => nodeId.trim());

	let typed = $state('');
	let membership = $state(false);
	let fenced = $state(false);
	let busy = $state(false);
	let failure = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	let ready = $derived(typed.trim() === target && membership && fenced);

	async function confirm() {
		if (!ready || busy) return;
		busy = true;
		failure = '';
		const owns = planClusterLeaveRestart();
		try {
			const response = await forceResetCluster(target, membership, fenced);
			if (closed) return;
			if (response.error) {
				if (owns) connection.plannedRestart = null;
				failure = getClusterLeaveErrorMessage(`${response.message}: ${errorDetail(response)}`);
				return;
			}
			onRestart();
			await refreshClusterAfterLifecycleChange();
			toast.success('Local cluster state reset. Sylve is restarting…', {
				position: 'bottom-center'
			});
			onClose();
		} catch {
			if (owns) connection.plannedRestart = null;
			if (!closed) failure = 'The local cluster state couldn’t be reset.';
		} finally {
			if (!closed) busy = false;
		}
	}
</script>

{#snippet check(key: string, label: string, checked: boolean, set: (value: boolean) => void)}
	<div class="flex items-start gap-2">
		<Checkbox
			id="{id}-{key}"
			class="mt-0.5"
			{checked}
			onCheckedChange={(value) => set(value === true)}
			disabled={busy}
		/>
		<Label for="{id}-{key}" class="block leading-snug font-normal">{label}</Label>
	</div>
{/snippet}

<AlertDialog.Root
	open
	onOpenChange={(open) => {
		if (!open && !busy) onClose();
	}}
>
	<AlertDialog.Content
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0"
		escapeKeydownBehavior={busy ? 'ignore' : 'close'}
		aria-busy={busy}
	>
		<div class="flex shrink-0 items-start justify-between gap-3 border-b px-4 pt-4 pb-3">
			<AlertDialog.Header class="min-w-0 text-left">
				<AlertDialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
					<span
						class="icon-[lucide--octagon-alert] text-destructive size-5 shrink-0"
						aria-hidden="true"
					></span>
					<span class="min-w-0">Force a local reset?</span>
				</AlertDialog.Title>
			</AlertDialog.Header>
			<AlertDialog.Cancel disabled={busy}>
				{#snippet child({ props })}
					<Button {...props} variant="ghost" size="icon" class="size-9 shrink-0" disabled={busy}>
						<span class="icon-[lucide--x] size-5" aria-hidden="true"></span>
						<span class="sr-only">Close</span>
					</Button>
				{/snippet}
			</AlertDialog.Cancel>
		</div>
		<div class="min-h-0 flex-1 space-y-4 overflow-y-auto p-4 text-sm">
			<AlertDialog.Description class="leading-relaxed text-pretty break-words">
				This only resets this machine. It stays in the surviving members’ Raft membership, so keep
				duplicate workloads and shared storage isolated. Sylve then restarts.
			</AlertDialog.Description>
			<div class="space-y-2">
				<Label for="{id}-node" class="font-normal">Type this node’s ID to confirm</Label>
				<Input
					id="{id}-node"
					value={typed}
					placeholder="Node ID"
					class="font-mono text-xs"
					autocomplete="off"
					spellcheck={false}
					disabled={busy}
					oninput={(event) => (typed = event.currentTarget.value)}
				/>
				<p class="text-muted-foreground font-mono text-xs break-all">{target}</p>
			</div>
			<div class="space-y-3 rounded-md border p-3">
				{@render check(
					'membership',
					'The other members’ membership is repaired, or will be separately',
					membership,
					(value) => (membership = value)
				)}
				{@render check(
					'fenced',
					'Duplicate workloads and shared storage are fenced off',
					fenced,
					(value) => (fenced = value)
				)}
			</div>
			{#if failure}
				<p class="text-destructive break-words" role="alert">{failure}</p>
			{/if}
		</div>
		<AlertDialog.Footer class="shrink-0 border-t p-4">
			<Button
				variant="destructive"
				class="gap-2"
				disabled={!ready || busy}
				onclick={() => void confirm()}
			>
				{#if busy}
					<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
					Resetting…
				{:else}
					Force Local Reset
				{/if}
			</Button>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>
