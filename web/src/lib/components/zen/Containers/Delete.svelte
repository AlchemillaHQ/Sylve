<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { deleteContainer } from '$lib/api/container/container';
	import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import { containerTitle } from '$lib/types/container/container';
	import { describeContainerError } from '$lib/utils/container/errors';
	import { isAPIResponse } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import { isRunning, type Item } from './containers';

	type Target = { kind: 'container'; container: Item } | { kind: 'stack'; title: string };

	let {
		hostname,
		target,
		members,
		onClose,
		onDone
	}: {
		hostname: string;
		target: Target;
		members: Item[];
		onClose: () => void;
		onDone: () => void;
	} = $props();

	const id = $props.id();
	const chosen = untrack(() => target);
	const stack = untrack(() => members);
	const single = chosen.kind === 'container' ? chosen.container : null;
	const stackTitle = chosen.kind === 'stack' ? chosen.title : (single?.stackTitle ?? '');
	const pool = (single ?? stack[0])?.pool ?? '';

	let whole = $state(chosen.kind === 'stack');
	let volumes = $state(false);
	let busy = $state(false);
	let failure = $state('');
	let closed = false;
	const queued = new SvelteSet<number>();

	let doomed = $derived(whole ? stack : single ? [single] : []);
	let running = $derived(doomed.filter(isRunning).length);
	let title = $derived(
		whole ? `the ${stackTitle || 'stack'} stack` : single ? containerTitle(single) : ''
	);

	onDestroy(() => (closed = true));

	async function confirm() {
		if (busy) return;
		busy = true;
		failure = '';
		const order = doomed
			.filter((container) => !queued.has(container.ocId))
			.sort((a, b) => b.ocId - a.ocId);
		try {
			for (const container of order) {
				const result = await deleteContainer(container.ocId, volumes, hostname);
				if (closed) return;
				if (!isAPIResponse(result)) queued.add(container.ocId);
				else {
					const problem = describeContainerError(result);
					failure = `${containerTitle(container)}: ${problem.title}${problem.detail ? ` (${problem.detail})` : ''}`;
					onDone();
					return;
				}
			}
			toast.success(whole ? `Deleting the ${stackTitle} stack…` : `Deleting ${title}…`, {
				position: 'bottom-center'
			});
			onDone();
			onClose();
		} catch {
			if (!closed) failure = `${title} couldn’t be deleted.`;
		} finally {
			if (!closed) busy = false;
		}
	}
</script>

{#snippet option(key: string, text: string, checked: boolean, set: (value: boolean) => void)}
	<div class="flex items-start gap-2">
		<Checkbox
			id="{id}-{key}"
			class="mt-0.5"
			{checked}
			disabled={busy || queued.size > 0}
			onCheckedChange={(value) => set(value === true)}
		/>
		<Label for="{id}-{key}" class="block leading-snug font-normal">{text}</Label>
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
					<span class="icon-[lucide--trash-2] text-destructive size-5 shrink-0" aria-hidden="true"
					></span>
					{whole ? 'Delete Stack?' : 'Delete Container?'}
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
		<div class="min-h-0 flex-1 space-y-4 overflow-y-auto p-4">
			<AlertDialog.Description class="w-full text-left leading-relaxed text-pretty break-words">
				{#if whole}
					<span class="text-foreground font-semibold break-all">{stackTitle}</span>
					and its {stack.length} containers are deleted from
					<span class="text-foreground font-semibold break-words">{hostname}</span>.
				{:else if single}
					<span class="text-foreground font-semibold break-all">{containerTitle(single)}</span>
					<span class="text-muted-foreground font-mono text-xs">({single.ocId})</span>
					is deleted from
					<span class="text-foreground font-semibold break-words">{hostname}</span>.
				{/if}
				{#if running === 1 && doomed.length === 1}
					It’s running, so it’s stopped first.
				{:else if running}
					Running containers are stopped first.
				{/if}
			</AlertDialog.Description>
			{#if whole}
				<ul class="divide-y rounded-md border text-sm">
					{#each stack as member (member.ocId)}
						<li class="flex min-w-0 items-baseline justify-between gap-3 px-3 py-2">
							<span class="truncate">{containerTitle(member)}</span>
							<span class="text-muted-foreground shrink-0 font-mono text-xs">{member.ocId}</span>
						</li>
					{/each}
				</ul>
			{/if}
			<div class="space-y-2 rounded-md border p-3 text-sm">
				{#if single && stack.length > 1}
					{@render option(
						'stack',
						`Delete the whole ${stackTitle} stack (${stack.length} containers)`,
						whole,
						(value) => (whole = value)
					)}
				{/if}
				{@render option(
					'volumes',
					whole
						? `Delete their volumes and the stack’s folders${pool ? ` on ${pool}` : ''}`
						: `Delete its volumes${pool ? ` on ${pool}` : ''}`,
					volumes,
					(value) => (volumes = value)
				)}
				<p class="text-muted-foreground text-xs leading-5">
					Mounted ZFS datasets and host directories are never deleted.
				</p>
			</div>
			{#if failure}
				<p class="text-destructive text-sm break-words" role="alert">{failure}</p>
			{/if}
		</div>
		<AlertDialog.Footer class="shrink-0 gap-2 border-t p-4">
			<Button variant="destructive" class="gap-2" disabled={busy} onclick={confirm}>
				{#if busy}
					<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
					Deleting…
				{:else if failure}
					Try Again
				{:else}
					Delete
				{/if}
			</Button>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>
