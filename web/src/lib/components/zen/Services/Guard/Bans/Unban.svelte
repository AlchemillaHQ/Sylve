<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { deleteGuardBan } from '$lib/api/services/guard';
	import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import type { GuardBan } from '$lib/types/services/guard';
	import { isRequestCancellation } from '$lib/utils/http';
	import { onDestroy } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { BAN_NOT_FOUND, guardCode, protectionLabel, requestError } from '../guard';

	let {
		hostname,
		ban,
		onClose,
		onDone
	}: {
		hostname: string;
		ban: GuardBan;
		onClose: () => void;
		onDone: () => void;
	} = $props();

	const lifetime = new AbortController();
	let removing = $state(false);
	let failure = $state('');

	onDestroy(() => lifetime.abort());

	async function confirm() {
		if (removing) return;
		removing = true;
		failure = '';
		try {
			const response = await deleteGuardBan(ban.id, { hostname, signal: lifetime.signal });
			if (lifetime.signal.aborted) return;
			if (response.status === 'success' || guardCode(response) === BAN_NOT_FOUND) {
				toast.success(`${ban.address} unbanned`, { position: 'bottom-center' });
				onDone();
				onClose();
				return;
			}
			failure = requestError(response, 'The ban couldn’t be lifted.');
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			failure = 'The ban couldn’t be lifted.';
		} finally {
			if (!lifetime.signal.aborted) removing = false;
		}
	}
</script>

<AlertDialog.Root
	open
	onOpenChange={(open) => {
		if (!open && !removing) onClose();
	}}
>
	<AlertDialog.Content
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0"
		escapeKeydownBehavior={removing ? 'ignore' : 'close'}
		aria-busy={removing}
	>
		<div class="flex shrink-0 items-start justify-between gap-3 border-b px-4 pt-4 pb-3">
			<AlertDialog.Header class="min-w-0 text-left">
				<AlertDialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
					<span
						class="icon-[lucide--shield-off] text-zen-highlight-foreground size-5 shrink-0"
						aria-hidden="true"
					></span>
					Unban Address?
				</AlertDialog.Title>
			</AlertDialog.Header>
			<AlertDialog.Cancel disabled={removing}>
				{#snippet child({ props })}
					<Button
						{...props}
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						disabled={removing}
					>
						<span class="icon-[lucide--x] size-5" aria-hidden="true"></span>
						<span class="sr-only">Close</span>
					</Button>
				{/snippet}
			</AlertDialog.Cancel>
		</div>
		<div class="min-h-0 flex-1 space-y-4 overflow-y-auto p-4">
			<AlertDialog.Description class="w-full text-left leading-relaxed text-pretty break-words">
				<span class="text-foreground font-mono font-semibold break-all">{ban.address}</span>
				is let back in to {protectionLabel(ban.protection)} on
				<span class="text-foreground text-sm font-semibold break-words">{hostname}</span>
				right away. If it keeps failing to sign in, Guard bans it again.
			</AlertDialog.Description>
			{#if failure}
				<p class="text-destructive text-sm break-words" role="alert">{failure}</p>
			{/if}
		</div>
		<AlertDialog.Footer class="shrink-0 border-t p-4">
			<Button class="gap-2" disabled={removing} onclick={confirm}>
				{#if removing}
					<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
					Unbanning…
				{:else if failure}
					Try Again
				{:else}
					Unban
				{/if}
			</Button>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>
