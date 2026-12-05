<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import {
		keepFirewallAdvancedChange,
		revertFirewallAdvancedChange
	} from '$lib/api/network/firewall';
	import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import type { FirewallAdvancedPending } from '$lib/types/network/firewall';
	import { isRequestCancellation } from '$lib/utils/http';
	import { onDestroy, onMount, untrack } from 'svelte';
	import { errorCode } from '../../../Shares/shared';
	import { requestError } from './advanced';

	let {
		hostname,
		pending,
		onDone
	}: {
		hostname: string;
		pending: FirewallAdvancedPending;
		onDone: (outcome: 'kept' | 'reverted' | 'expired') => void;
	} = $props();

	const lifetime = new AbortController();
	const { token, expiresAt } = untrack(() => pending);
	const deadline = new Date(expiresAt).getTime();
	let now = $state(Date.now());
	let busy = $state<'keep' | 'revert' | null>(null);
	let failure = $state('');
	let left = $derived(Math.max(0, Math.ceil((deadline - now) / 1000)));
	let expired = $derived(left === 0);
	let finished = false;

	function finish(outcome: 'kept' | 'reverted' | 'expired') {
		if (finished) return;
		finished = true;
		onDone(outcome);
	}

	onMount(() => {
		const timer = setInterval(() => {
			now = Date.now();
			if (now >= deadline + 3000 && !busy) finish('expired');
		}, 250);
		return () => clearInterval(timer);
	});
	onDestroy(() => lifetime.abort());

	async function act(action: 'keep' | 'revert') {
		if (busy || expired) return;
		busy = action;
		failure = '';
		const fallback = action === 'keep' ? 'They couldn’t be kept.' : 'They couldn’t be undone.';
		try {
			const options = { hostname, signal: lifetime.signal };
			const response =
				action === 'keep'
					? await keepFirewallAdvancedChange(token, options)
					: await revertFirewallAdvancedChange(token, options);
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				finish(action === 'keep' ? 'kept' : 'reverted');
				return;
			}
			if (errorCode(response) === 'firewall_advanced_change_not_pending') {
				finish('expired');
				return;
			}
			failure = requestError(response, fallback);
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			failure = `${fallback} Sylve couldn’t be reached, so they’ll be undone when the time runs out.`;
		} finally {
			if (!lifetime.signal.aborted) busy = null;
		}
	}
</script>

<AlertDialog.Root open>
	<AlertDialog.Content
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0"
		escapeKeydownBehavior="ignore"
		interactOutsideBehavior="ignore"
		aria-busy={busy !== null}
	>
		<div class="shrink-0 border-b px-4 pt-4 pb-3">
			<AlertDialog.Header class="min-w-0 text-left">
				<AlertDialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
					<span
						class="icon-[lucide--timer] text-zen-highlight-foreground size-5 shrink-0"
						aria-hidden="true"
					></span>
					Keep These Changes?
				</AlertDialog.Title>
			</AlertDialog.Header>
		</div>
		<div class="min-h-0 flex-1 space-y-3 overflow-y-auto p-4">
			<AlertDialog.Description class="w-full text-left leading-relaxed text-pretty">
				The new Advanced settings are live on
				<span class="text-foreground font-semibold break-words">{hostname}</span>. Before keeping
				them, open Sylve in a new private window and check you can still sign in: this page’s own
				connection keeps working even if new ones are blocked.
			</AlertDialog.Description>
			<p
				class="flex items-center gap-2 rounded-md border px-3 py-2 text-sm tabular-nums"
				aria-live="polite"
			>
				<span class="icon-[lucide--undo-2] text-muted-foreground size-4 shrink-0" aria-hidden="true"
				></span>
				{#if expired}
					Undoing them…
				{:else}
					If you don’t keep them, they’re undone in {Math.floor(left / 60)}:{String(
						left % 60
					).padStart(2, '0')}.
				{/if}
			</p>
			{#if failure}
				<p class="text-destructive text-sm break-words" role="alert">{failure}</p>
			{/if}
		</div>
		<AlertDialog.Footer class="shrink-0 border-t p-4">
			<Button
				variant="outline"
				class="h-9 gap-2"
				disabled={busy !== null || expired}
				onclick={() => void act('revert')}
			>
				{#if busy === 'revert'}
					<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
					Undoing…
				{:else}
					Undo Now
				{/if}
			</Button>
			<Button
				class="h-9 gap-2"
				disabled={busy !== null || expired}
				onclick={() => void act('keep')}
			>
				{#if busy === 'keep'}
					<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
					Keeping…
				{:else}
					Keep Changes
				{/if}
			</Button>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>
