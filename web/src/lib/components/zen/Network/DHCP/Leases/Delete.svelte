<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { deleteDHCPLease, deleteDynamicDHCPLease } from '$lib/api/network/dhcp';
	import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import { isRequestCancellation } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { errorCode } from '../../../Shares/shared';
	import { requestError, type LeaseRow } from '../dhcp';

	let {
		hostname,
		row,
		onClose,
		onDone
	}: {
		hostname: string;
		row: LeaseRow;
		onClose: () => void;
		onDone: () => void;
	} = $props();

	const lifetime = new AbortController();
	const target = untrack(() => row);
	const reserved = target.kind === 'reserved';
	const name = target.hostname || target.ip;
	let working = $state(false);
	let failure = $state('');

	onDestroy(() => lifetime.abort());

	async function confirm() {
		if (working) return;
		working = true;
		failure = '';
		const options = { hostname, signal: lifetime.signal };
		const fallback = reserved ? 'It couldn’t be deleted.' : 'It couldn’t be released.';
		try {
			const response = target.lease
				? await deleteDHCPLease(target.lease.id, options)
				: await deleteDynamicDHCPLease(target.identity, target.ip, options);
			if (lifetime.signal.aborted) return;
			const gone = reserved ? 'dhcp_lease_not_found' : 'dynamic_dhcp_lease_not_found';
			if (response.status === 'success' || errorCode(response) === gone) {
				toast.success(reserved ? `Reservation for ${name} deleted` : `Lease for ${name} released`, {
					position: 'bottom-center'
				});
				onDone();
				onClose();
				return;
			}
			failure = requestError(response, fallback);
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			failure = fallback;
		} finally {
			if (!lifetime.signal.aborted) working = false;
		}
	}
</script>

<AlertDialog.Root
	open
	onOpenChange={(open) => {
		if (!open && !working) onClose();
	}}
>
	<AlertDialog.Content
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0"
		escapeKeydownBehavior={working ? 'ignore' : 'close'}
		aria-busy={working}
	>
		<div class="flex shrink-0 items-start justify-between gap-3 border-b px-4 pt-4 pb-3">
			<AlertDialog.Header class="min-w-0 text-left">
				<AlertDialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
					<span
						class="{reserved
							? 'icon-[lucide--trash-2]'
							: 'icon-[lucide--unplug]'} text-destructive size-5 shrink-0"
						aria-hidden="true"
					></span>
					{reserved ? 'Delete Reservation?' : 'Release Lease?'}
				</AlertDialog.Title>
			</AlertDialog.Header>
			<AlertDialog.Cancel disabled={working}>
				{#snippet child({ props })}
					<Button {...props} variant="ghost" size="icon" class="size-9 shrink-0" disabled={working}>
						<span class="icon-[lucide--x] size-5" aria-hidden="true"></span>
						<span class="sr-only">Close</span>
					</Button>
				{/snippet}
			</AlertDialog.Cancel>
		</div>
		<div class="min-h-0 flex-1 space-y-4 overflow-y-auto p-4">
			<AlertDialog.Description class="w-full text-left leading-relaxed text-pretty break-words">
				{#if reserved}
					The reservation of
					<span class="text-foreground font-mono text-sm font-semibold break-all">{target.ip}</span>
					for
					<span class="text-foreground font-semibold break-all">{name}</span>
					will be removed from
					<span class="text-foreground text-sm font-semibold break-words">{hostname}</span>. The
					client gets an address from the pool next time it asks.
				{:else}
					<span class="text-foreground font-semibold break-all">{name}</span>
					loses its lease on
					<span class="text-foreground font-mono text-sm font-semibold break-all">{target.ip}</span>
					and dnsmasq restarts. The client usually just asks again and gets an address back.
				{/if}
			</AlertDialog.Description>
			{#if failure}
				<p class="text-destructive text-sm break-words" role="alert">{failure}</p>
			{/if}
		</div>
		<AlertDialog.Footer class="shrink-0 border-t p-4">
			<Button variant="destructive" class="gap-2" disabled={working} onclick={confirm}>
				{#if working}
					<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
					{reserved ? 'Deleting…' : 'Releasing…'}
				{:else if failure}
					Try Again
				{:else}
					{reserved ? 'Delete Reservation' : 'Release Lease'}
				{/if}
			</Button>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>
