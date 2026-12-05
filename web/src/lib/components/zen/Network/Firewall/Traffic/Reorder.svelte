<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { reorderFirewallTrafficRules } from '$lib/api/network/firewall';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import { isRequestCancellation } from '$lib/utils/http';
	import { onDestroy, tick, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { errorCode } from '../../../Shares/shared';
	import {
		reorderRequest,
		requestError,
		ruleSummary,
		validationDetail,
		type Rule
	} from './traffic';

	let {
		hostname,
		rows,
		onClose,
		onDone
	}: {
		hostname: string;
		rows: Rule[];
		onClose: () => void;
		onDone: () => void;
	} = $props();

	const id = $props.id();
	const lifetime = new AbortController();
	const snapshot = untrack(() => rows.map((rule) => ({ ...rule })));
	const managed = snapshot.filter((rule) => !rule.visible);
	const byId = new Map(snapshot.map((rule) => [rule.id, rule]));
	const initial = snapshot.filter((rule) => rule.visible).map((rule) => rule.id);

	let order = $state([...initial]);
	let dragging = $state<number | null>(null);
	let saving = $state(false);
	let failure = $state('');
	let detail = $state('');
	let announcement = $state('');
	let list = $state<HTMLOListElement | null>(null);
	let changed = $derived(order.join() !== initial.join());

	onDestroy(() => lifetime.abort());

	function announce(ruleId: number) {
		announcement = `${byId.get(ruleId)?.name} moved to position ${managed.length + order.indexOf(ruleId) + 1} of ${managed.length + order.length}`;
	}

	async function place(ruleId: number, to: number, focus: string) {
		const from = order.indexOf(ruleId);
		const target = Math.max(0, Math.min(order.length - 1, to));
		if (from < 0 || from === target) return;
		const next = order.filter((entry) => entry !== ruleId);
		next.splice(target, 0, ruleId);
		order = next;
		failure = '';
		announce(ruleId);
		await tick();
		const control = list?.querySelector<HTMLElement>(
			`[data-rule="${ruleId}"] [data-control="${focus}"]:not(:disabled)`
		);
		(
			control ?? list?.querySelector<HTMLElement>(`[data-rule="${ruleId}"] [data-control="handle"]`)
		)?.focus();
	}

	function start(event: PointerEvent, ruleId: number) {
		if (saving || event.button !== 0) return;
		event.preventDefault();
		list?.setPointerCapture(event.pointerId);
		dragging = ruleId;
	}

	function drag(event: PointerEvent) {
		if (dragging === null || !list) return;
		const viewport = list.closest<HTMLElement>('[data-slot="scroll-area-viewport"]');
		if (viewport) {
			const bounds = viewport.getBoundingClientRect();
			if (event.clientY < bounds.top + 32) viewport.scrollBy(0, -12);
			else if (event.clientY > bounds.bottom - 32) viewport.scrollBy(0, 12);
		}
		const current = dragging;
		const above = [...list.querySelectorAll<HTMLElement>('[data-rule]')].filter((item) => {
			if (Number(item.dataset.rule) === current) return false;
			const box = item.getBoundingClientRect();
			return box.top + box.height / 2 < event.clientY;
		}).length;
		if (order.indexOf(current) !== above) {
			const next = order.filter((entry) => entry !== current);
			next.splice(above, 0, current);
			order = next;
		}
	}

	function stop() {
		if (dragging === null) return;
		const ruleId = dragging;
		dragging = null;
		announce(ruleId);
	}

	function keydown(event: KeyboardEvent, ruleId: number) {
		const index = order.indexOf(ruleId);
		const to =
			event.key === 'ArrowUp'
				? index - 1
				: event.key === 'ArrowDown'
					? index + 1
					: event.key === 'Home'
						? 0
						: event.key === 'End'
							? order.length - 1
							: null;
		if (to === null) return;
		event.preventDefault();
		void place(ruleId, to, 'handle');
	}

	async function save() {
		if (saving || !changed) return;
		saving = true;
		failure = '';
		detail = '';
		try {
			const response = await reorderFirewallTrafficRules(reorderRequest(order), {
				hostname,
				signal: lifetime.signal
			});
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				toast.success('Rule order saved', { position: 'bottom-center' });
				onDone();
				onClose();
				return;
			}
			if (
				['firewall_traffic_rule_conflict', 'firewall_traffic_rule_not_found'].includes(
					errorCode(response)
				)
			) {
				failure = 'The rules changed while this was open. Close it and open Reorder again.';
				onDone();
				return;
			}
			failure = requestError(response, 'The order couldn’t be saved.');
			detail = validationDetail(response);
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			failure = 'The order couldn’t be saved.';
		} finally {
			if (!lifetime.signal.aborted) saving = false;
		}
	}
</script>

{#snippet arrow(rule: Rule, index: number, control: 'up' | 'down', disabled: boolean)}
	<Button
		type="button"
		variant="ghost"
		size="icon"
		class="size-8 shrink-0"
		data-control={control}
		disabled={saving || disabled}
		aria-label="Move {control} {rule.name}"
		onclick={() => void place(rule.id, control === 'up' ? index - 1 : index + 1, control)}
	>
		<span
			class="{control === 'up' ? 'icon-[lucide--arrow-up]' : 'icon-[lucide--arrow-down]'} size-4"
			aria-hidden="true"
		></span>
	</Button>
{/snippet}

{#snippet entry(rule: Rule, position: number)}
	<span class="text-muted-foreground w-6 shrink-0 text-right text-xs tabular-nums">{position}</span>
	<span class="grid min-w-0 flex-1">
		<span class="flex min-w-0 items-baseline gap-2">
			<span class="truncate text-sm font-medium">{rule.name}</span>
			{#if !rule.enabled}
				<span class="text-muted-foreground shrink-0 text-xs">Disabled</span>
			{/if}
		</span>
		<span class="text-muted-foreground truncate text-xs">{ruleSummary(rule)}</span>
	</span>
{/snippet}

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open && !saving) onClose();
	}}
>
	<Dialog.Content
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 sm:max-w-lg"
		showCloseButton={false}
		escapeKeydownBehavior={saving || dragging !== null ? 'ignore' : 'close'}
		interactOutsideBehavior={saving ? 'ignore' : 'close'}
		onOpenAutoFocus={(event) => {
			event.preventDefault();
			list?.querySelector<HTMLElement>('[data-control="handle"]')?.focus();
		}}
		aria-busy={saving}
	>
		<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
			<Dialog.Header class="min-w-0 text-left">
				<Dialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
					<span
						class="icon-[lucide--arrow-up-down] text-zen-highlight-foreground size-5 shrink-0"
						aria-hidden="true"
					></span>
					Reorder Rules
				</Dialog.Title>
				<Dialog.Description class="sr-only">
					Change the order PF checks the traffic rules in.
				</Dialog.Description>
			</Dialog.Header>
			<div class="flex items-center gap-1">
				<span id="{id}-help" class="sr-only">
					PF checks the rules from top to bottom. The last matching rule decides, unless a matching
					rule is Quick, which decides at once.
				</span>
				<Tooltip.Root delayDuration={150}>
					<Tooltip.Trigger
						type="button"
						aria-label="Help for rule order"
						aria-describedby="{id}-help"
						class="text-muted-foreground hover:text-foreground focus-visible:ring-ring inline-flex size-9 shrink-0 items-center justify-center rounded-md focus-visible:ring-2 focus-visible:outline-none"
					>
						<span class="icon-[lucide--circle-help] size-4" aria-hidden="true"></span>
					</Tooltip.Trigger>
					<Tooltip.Content
						side="bottom"
						align="end"
						sideOffset={6}
						class="max-w-72 text-left leading-5"
					>
						PF checks the rules from top to bottom. The last matching rule decides, unless a
						matching rule is Quick, which decides at once.
					</Tooltip.Content>
				</Tooltip.Root>
				<Dialog.Close disabled={saving}>
					{#snippet child({ props })}
						<Button
							{...props}
							variant="ghost"
							size="icon"
							class="size-9 shrink-0"
							disabled={saving}
						>
							<span class="icon-[lucide--x] size-5" aria-hidden="true"></span>
							<span class="sr-only">Close</span>
						</Button>
					{/snippet}
				</Dialog.Close>
			</div>
		</div>
		<ScrollArea
			class="flex min-h-0 flex-1 flex-col"
			fade
			scrollbarYClasses="hidden"
			viewportProps={{
				class: 'min-h-0 flex-1 overscroll-contain',
				role: 'region',
				'aria-label': 'Rules in order',
				tabindex: 0
			}}
		>
			<div class="space-y-1 p-3">
				{#if managed.length}
					<ol class="space-y-1" aria-label="Rules managed by Sylve">
						{#each managed as rule, index (rule.id)}
							<li
								class="bg-muted/40 text-muted-foreground flex min-h-12 items-center gap-2 rounded-md border border-dashed px-2 py-1.5"
							>
								<span
									class="flex size-8 shrink-0 items-center justify-center"
									title="Managed by Sylve"
								>
									<span class="icon-[lucide--lock] size-4" aria-hidden="true"></span>
									<span class="sr-only">Managed by Sylve, stays first</span>
								</span>
								{@render entry(rule, index + 1)}
							</li>
						{/each}
					</ol>
				{/if}
				<span id="{id}-keys" class="sr-only">
					Use the up and down arrow keys to move the rule, Home and End for the top and bottom.
				</span>
				<ol
					bind:this={list}
					class="space-y-1 {dragging === null ? '' : 'select-none'}"
					aria-label="Rules"
					onpointermove={drag}
					onpointerup={stop}
					onpointercancel={stop}
					onlostpointercapture={stop}
				>
					{#each order as ruleId, index (ruleId)}
						{@const rule = byId.get(ruleId)}
						{#if rule}
							<li
								data-rule={rule.id}
								class="bg-card flex min-h-12 items-center gap-2 rounded-md border px-2 py-1.5 {dragging ===
								rule.id
									? 'border-primary ring-primary/30 relative z-10 shadow-md ring-2'
									: ''}"
							>
								<button
									type="button"
									data-control="handle"
									class="text-muted-foreground hover:text-foreground focus-visible:ring-ring flex size-8 shrink-0 touch-none items-center justify-center rounded-md focus-visible:ring-2 focus-visible:outline-none {saving
										? 'cursor-not-allowed opacity-50'
										: dragging === rule.id
											? 'cursor-grabbing'
											: 'cursor-grab'}"
									aria-label="Move {rule.name}"
									aria-describedby="{id}-keys"
									disabled={saving}
									onpointerdown={(event) => start(event, rule.id)}
									onkeydown={(event) => keydown(event, rule.id)}
								>
									<span class="icon-[lucide--grip-vertical] size-4" aria-hidden="true"></span>
								</button>
								{@render entry(rule, managed.length + index + 1)}
								<div class="flex shrink-0 items-center">
									{@render arrow(rule, index, 'up', index === 0)}
									{@render arrow(rule, index, 'down', index === order.length - 1)}
								</div>
							</li>
						{/if}
					{/each}
				</ol>
				<p class="sr-only" aria-live="polite">{announcement}</p>
			</div>
		</ScrollArea>
		{#if failure}
			<div class="shrink-0 space-y-2 border-t px-4 py-3" role="alert">
				<p class="text-destructive text-sm break-words">{failure}</p>
				{#if detail}
					<ScrollArea
						class="rounded-md border"
						fade
						scrollbarYClasses="hidden"
						viewportProps={{
							class: 'max-h-32',
							role: 'region',
							'aria-label': 'PF output',
							tabindex: 0
						}}
					>
						<pre class="p-2 font-mono text-xs break-words whitespace-pre-wrap">{detail}</pre>
					</ScrollArea>
				{/if}
			</div>
		{/if}
		<div class="flex shrink-0 items-center justify-between gap-3 border-t p-4">
			<Button
				type="button"
				variant="outline"
				class="h-9"
				disabled={saving || !changed}
				onclick={() => {
					order = [...initial];
					failure = '';
					detail = '';
				}}
			>
				Reset
			</Button>
			<Button type="button" class="h-9 gap-2" disabled={saving || !changed} onclick={save}>
				{#if saving}
					<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
					Saving…
				{:else}
					Save Order
				{/if}
			</Button>
		</div>
	</Dialog.Content>
</Dialog.Root>
