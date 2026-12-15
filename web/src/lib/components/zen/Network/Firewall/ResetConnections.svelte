<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { resetFirewallStates } from '$lib/api/network/firewall';
	import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import { isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import {
		RESET_CONNECTIONS_HELP,
		RESET_CONNECTIONS_WARNING,
		resetConnectionsError
	} from '$lib/utils/network/firewall-states';
	import { onDestroy } from 'svelte';
	import { toast } from 'svelte-sonner';

	let { hostname }: { hostname: string } = $props();

	const lifetime = new AbortController();
	let open = $state(false);
	let resetting = $state(false);
	let failure = $state('');

	onDestroy(() => lifetime.abort());

	async function confirm() {
		if (resetting) return;
		resetting = true;
		failure = '';
		try {
			const response = await resetFirewallStates({ hostname, signal: lifetime.signal });
			if (lifetime.signal.aborted) return;
			if (isAPIResponse(response)) {
				failure = resetConnectionsError(response);
				return;
			}
			toast.success('Connections reset', { position: 'bottom-center' });
			open = false;
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			failure = 'The connections couldn’t be reset.';
		} finally {
			if (!lifetime.signal.aborted) resetting = false;
		}
	}
</script>

<Button
	variant="outline"
	class="h-9 gap-2"
	aria-label="Reset Connections"
	onclick={() => {
		failure = '';
		open = true;
	}}
>
	<span class="icon-[lucide--unplug] size-4" aria-hidden="true"></span>
	<span class="hidden sm:inline">Reset Connections</span>
</Button>

{#if open}
	<AlertDialog.Root
		open
		onOpenChange={(next) => {
			if (!next && !resetting) open = false;
		}}
	>
		<AlertDialog.Content
			class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0"
			escapeKeydownBehavior={resetting ? 'ignore' : 'close'}
			aria-busy={resetting}
		>
			<div class="flex shrink-0 items-start justify-between gap-3 border-b px-4 pt-4 pb-3">
				<AlertDialog.Header class="min-w-0 text-left">
					<AlertDialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
						<span class="icon-[lucide--unplug] text-destructive size-5 shrink-0" aria-hidden="true"
						></span>
						Reset Connections?
					</AlertDialog.Title>
				</AlertDialog.Header>
				<AlertDialog.Cancel disabled={resetting}>
					{#snippet child({ props })}
						<Button
							{...props}
							variant="ghost"
							size="icon"
							class="size-9 shrink-0"
							disabled={resetting}
						>
							<span class="icon-[lucide--x] size-5" aria-hidden="true"></span>
							<span class="sr-only">Close</span>
						</Button>
					{/snippet}
				</AlertDialog.Cancel>
			</div>
			<div class="min-h-0 flex-1 space-y-4 overflow-y-auto p-4">
				<AlertDialog.Description class="w-full text-left leading-relaxed text-pretty break-words">
					{RESET_CONNECTIONS_HELP}
				</AlertDialog.Description>
				<p
					class="flex items-start gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-sm"
					role="note"
				>
					<span
						class="icon-[lucide--triangle-alert] mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-400"
						aria-hidden="true"
					></span>
					<span>
						{RESET_CONNECTIONS_WARNING} This affects
						<span class="text-foreground font-semibold break-words">{hostname}</span>.
					</span>
				</p>
				{#if failure}
					<p class="text-destructive text-sm break-words" role="alert">{failure}</p>
				{/if}
			</div>
			<AlertDialog.Footer class="shrink-0 border-t p-4">
				<Button variant="destructive" class="gap-2" disabled={resetting} onclick={confirm}>
					{#if resetting}
						<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
						></span>
						Resetting…
					{:else if failure}
						Try Again
					{:else}
						Reset Connections
					{/if}
				</Button>
			</AlertDialog.Footer>
		</AlertDialog.Content>
	</AlertDialog.Root>
{/if}
