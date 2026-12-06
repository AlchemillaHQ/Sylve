<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import type { APIResponse } from '$lib/types/common';
	import { isRequestCancellation } from '$lib/utils/http';
	import { onDestroy } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { errorCode } from '../../Shares/shared';

	let {
		hostname,
		title,
		subject,
		effect,
		action,
		missing,
		done,
		describeError,
		onClose,
		onDone
	}: {
		hostname: string;
		title: string;
		subject: string;
		effect: string;
		action: (options: { hostname: string; signal: AbortSignal }) => Promise<APIResponse>;
		missing?: string;
		done: string;
		describeError: (response: APIResponse, fallback: string) => string;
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
			const response = await action({ hostname, signal: lifetime.signal });
			if (lifetime.signal.aborted) return;
			if (response.status === 'success' || errorCode(response) === missing) {
				toast.success(done, { position: 'bottom-center' });
				onDone();
				onClose();
				return;
			}
			failure = describeError(response, 'It couldn’t be removed.');
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			failure = 'It couldn’t be removed.';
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
					<span class="icon-[lucide--trash-2] text-destructive size-5 shrink-0" aria-hidden="true"
					></span>
					{title}?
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
				<span class="text-foreground font-semibold break-all">{subject}</span>
				will be removed from
				<span class="text-foreground text-sm font-semibold break-words">{hostname}</span>.
				{effect}
			</AlertDialog.Description>
			{#if failure}
				<p class="text-destructive text-sm break-words" role="alert">{failure}</p>
			{/if}
		</div>
		<AlertDialog.Footer class="shrink-0 border-t p-4">
			<Button variant="destructive" class="gap-2" disabled={removing} onclick={confirm}>
				{#if removing}
					<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
					Removing…
				{:else if failure}
					Try Again
				{:else}
					{title}
				{/if}
			</Button>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>
