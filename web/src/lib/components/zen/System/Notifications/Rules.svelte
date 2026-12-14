<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import {
		bulkDeleteNotificationRules,
		bulkUpdateNotificationRules,
		deleteNotificationRule,
		getNotificationRules,
		getNotificationTransports,
		updateNotificationRule
	} from '$lib/api/notifications';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed } from '$lib/stores/permissions.svelte';
	import type {
		NotificationRule,
		NotificationRulesConfig,
		NotificationRuleTemplate
	} from '$lib/types/notifications';
	import { isAPIResponse } from '$lib/utils/http';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { useInterval } from 'runed';
	import { onDestroy } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../../Datacenter/Backups/BlockedButton.svelte';
	import Confirm from '../../Datacenter/Backups/Confirm.svelte';
	import Dot from '../../Datacenter/Backups/Dot.svelte';
	import type { Outcome } from '../../Datacenter/Backups/shared';
	import {
		channelBlock,
		CHANNELS,
		problemOf,
		recall,
		remember,
		targetIcon,
		THRESHOLDS,
		updateOf,
		type Channel,
		type ChannelKey,
		type Transport
	} from './notifications';
	import RuleAdd from './RuleAdd.svelte';
	import RuleTest from './RuleTest.svelte';
	import Thresholds from './Thresholds.svelte';

	let { hostname }: { hostname: string } = $props();

	type Group = {
		kind: 'group';
		key: string;
		label: string;
		description: string;
		templateKey: string;
		targetType: string;
		rules: NotificationRule[];
		children: Item[];
	};
	type RuleItem = {
		kind: 'rule';
		key: string;
		rule: NotificationRule;
		targetType: string;
		children?: undefined;
	};
	type Item = Group | RuleItem;
	type Memory = { config: NotificationRulesConfig; transports: Transport[] | null };
	type Dialog =
		| { kind: 'add' }
		| { kind: 'test'; templateKey: string; targetKey: string }
		| { kind: 'thresholds' | 'remove'; id: number }
		| { kind: 'removeAll'; templateKey: string };

	const remembered = recall<Memory>('rules');
	const pending = new SvelteSet<string>();

	let config = $state.raw<NotificationRulesConfig | null>(remembered?.config ?? null);
	let transports = $state.raw<Transport[] | null>(remembered?.transports ?? null);
	let failed = $state(false);
	let loading = $state(false);
	let dialog = $state<Dialog | null>(null);
	let closed = false;
	let round = 0;

	let canModify = $derived(allowed('Sys.Modify', '/'));
	let block = $derived(canModify ? '' : 'You can’t change notification rules');
	let groups = $derived.by(() => {
		if (!config) return null;
		const templates = new Map(config.templates.map((template) => [template.key, template]));
		const keys = [
			...config.templates
				.filter(
					(template) =>
						template.targets.length ||
						config!.rules.some((rule) => rule.templateKey === template.key)
				)
				.map((template) => template.key),
			...config.rules
				.map((rule) => rule.templateKey)
				.filter((key, index, all) => !templates.has(key) && all.indexOf(key) === index)
		];
		return keys.map((key): Group => {
			const template: NotificationRuleTemplate | undefined = templates.get(key);
			const rules = config!.rules
				.filter((rule) => rule.templateKey === key)
				.sort((a, b) => a.targetLabel.localeCompare(b.targetLabel));
			return {
				kind: 'group',
				key: `group:${key}`,
				label: template?.label ?? rules[0]?.templateLabel ?? key,
				description: template?.description ?? '',
				templateKey: key,
				targetType: template?.targetType ?? '',
				rules,
				children: rules.map((rule) => ({
					kind: 'rule',
					key: `rule:${rule.id}`,
					rule,
					targetType: template?.targetType ?? ''
				}))
			};
		});
	});
	let missing = $derived(
		config
			? config.templates.reduce(
					(sum, template) =>
						sum +
						template.targets.filter(
							(target) =>
								!config!.rules.some(
									(rule) => rule.templateKey === template.key && rule.targetKey === target.key
								)
						).length,
					0
				)
			: 0
	);
	let current = $derived(
		dialog && (dialog.kind === 'thresholds' || dialog.kind === 'remove')
			? (config?.rules.find((rule) => rule.id === (dialog as { id: number }).id) ?? null)
			: null
	);

	async function load() {
		const mine = ++round;
		loading = true;
		try {
			const [rules, transportConfig] = await Promise.all([
				getNotificationRules().catch(() => null),
				getNotificationTransports().catch(() => null)
			]);
			if (closed || mine !== round) return;
			failed = !rules || isAPIResponse(rules);
			if (rules && !isAPIResponse(rules)) config = rules;
			if (transportConfig && !isAPIResponse(transportConfig)) {
				transports = transportConfig.transports;
			}
			if (config) remember<Memory>('rules', { config, transports });
		} finally {
			if (!closed && mine === round) loading = false;
		}
	}

	void load();
	useInterval(60_000, {
		callback: () => {
			if (storage.visible && !dialog && !pending.size) void load();
		}
	});
	onDestroy(() => (closed = true));

	function accept(next: NotificationRulesConfig) {
		config = next;
		remember<Memory>('rules', { config: next, transports });
	}

	function cellBlock(channel: Channel, key: string): string {
		return block || (pending.has(key) ? 'Saving…' : '') || channelBlock(channel, transports);
	}

	async function setChannel(rule: NotificationRule, channel: Channel, value: boolean) {
		const key = `rule:${rule.id}`;
		pending.add(key);
		try {
			const response = await updateNotificationRule(
				rule.id,
				updateOf(rule, { [channel.key]: value })
			).catch(() => null);
			if (closed) return;
			if (response && !isAPIResponse(response)) {
				accept(response);
				return;
			}
			const message = response
				? problemOf(response, 'The change couldn’t be saved.').message
				: 'Sylve couldn’t be reached.';
			toast.error(`${rule.targetLabel}: ${message}`, { position: 'bottom-center' });
		} finally {
			pending.delete(key);
		}
	}

	async function setGroupChannel(group: Group, channel: Channel, value: boolean) {
		pending.add(group.key);
		try {
			const response = await bulkUpdateNotificationRules({
				ids: group.rules.map((rule) => rule.id),
				[channel.key]: value
			}).catch(() => null);
			if (closed) return;
			if (response && !isAPIResponse(response)) {
				accept(response);
				return;
			}
			const message = response
				? problemOf(response, 'The change couldn’t be saved.').message
				: 'Sylve couldn’t be reached.';
			toast.error(`${group.label}: ${message}`, { position: 'bottom-center' });
		} finally {
			pending.delete(group.key);
		}
	}

	async function remove(rule: NotificationRule): Promise<Outcome> {
		const response = await deleteNotificationRule(rule.id).catch(() => null);
		if (response && !isAPIResponse(response)) {
			accept(response);
			toast.success(`Removed ${rule.templateLabel} for ${rule.targetLabel}`, {
				position: 'bottom-center'
			});
			return { error: '' };
		}
		if (!response) return { error: 'Sylve couldn’t be reached.' };
		const found = problemOf(response, 'The rule couldn’t be removed.');
		return { error: found.message, detail: found.detail };
	}

	async function removeAll(group: Group): Promise<Outcome> {
		const response = await bulkDeleteNotificationRules(group.rules.map((rule) => rule.id)).catch(
			() => null
		);
		if (response && !isAPIResponse(response)) {
			accept(response);
			toast.success(`Removed every ${group.label} rule`, { position: 'bottom-center' });
			return { error: '' };
		}
		if (!response) return { error: 'Sylve couldn’t be reached.' };
		const found = problemOf(response, 'The rules couldn’t be removed.');
		return { error: found.message, detail: found.detail };
	}

	function groupState(group: Group, key: ChannelKey): boolean | 'some' {
		const on = group.rules.filter((rule) => rule[key]).length;
		if (!on) return false;
		return on === group.rules.length ? true : 'some';
	}

	function isLastChild(row: Row<DataTableFeatures, Item>): boolean {
		if (!row.parentId) return true;
		const siblings = row.table.getRow(row.parentId, true).subRows;
		return siblings[siblings.length - 1]?.id === row.id;
	}

	function searchText(item: Item): string {
		return (
			item.kind === 'group' ? `${item.label} ${item.description}` : item.rule.targetLabel
		).toLocaleLowerCase();
	}

	const helper = createColumnHelper<DataTableFeatures, Item>();
	const columns = helper.columns([
		helper.accessor((item) => (item.kind === 'group' ? item.label : item.rule.targetLabel), {
			id: 'name',
			header: 'Event',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(nameCell, row)
		}),
		helper.accessor((item) => (item.kind === 'rule' ? Number(item.rule.active) : 0), {
			id: 'status',
			header: 'Status',
			enableGlobalFilter: false,
			enableSorting: false,
			cell: ({ row }) => renderSnippet(statusCell, row.original)
		}),
		...CHANNELS.map((channel) =>
			helper.display({
				id: channel.key,
				header: () => renderSnippet(channelHeader, channel),
				cell: ({ row }) => renderSnippet(channelCell, { item: row.original, channel }),
				enableSorting: false,
				enableGlobalFilter: false
			})
		),
		helper.display({
			id: 'actions',
			header: () => renderSnippet(actionsHeader, undefined),
			cell: ({ row }) => renderSnippet(rowActions, row.original),
			enableSorting: false,
			enableGlobalFilter: false
		})
	]);
</script>

{#snippet actionsHeader(_value: undefined)}
	<span class="sr-only">Actions</span>
{/snippet}

{#snippet channelHeader(channel: Channel)}
	<span class="flex flex-col items-center gap-0.5 text-center">
		<span class="{channel.icon} size-4" aria-hidden="true"></span>
		<span class="text-[11px] leading-4">{channel.label}</span>
	</span>
{/snippet}

{#snippet nameCell(row: Row<DataTableFeatures, Item>)}
	{@const item = row.original}
	{#if item.kind === 'group'}
		{@const open = row.getIsExpanded()}
		<div class="grid min-w-0 grid-cols-[1.5rem_1rem_minmax(0,1fr)] items-center gap-x-2">
			{#if item.rules.length}
				<button
					type="button"
					class="text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:ring-ring/50 -my-1 flex size-6 cursor-pointer items-center justify-center rounded-md outline-none focus-visible:ring-[3px]"
					aria-expanded={open}
					aria-label="{open ? 'Collapse' : 'Expand'} {item.label}"
					onclick={row.getToggleExpandedHandler()}
				>
					<span
						class="{open ? 'icon-[lucide--chevron-down]' : 'icon-[lucide--chevron-right]'} size-4"
						aria-hidden="true"
					></span>
				</button>
			{:else}
				<span class="size-6" aria-hidden="true"></span>
			{/if}
			<span class="icon-[lucide--bell] text-muted-foreground size-4" aria-hidden="true"></span>
			<span class="flex min-w-0 items-baseline gap-2">
				<span class="min-w-0 truncate font-medium" title={item.label}>{item.label}</span>
				{#if item.rules.length && !open}
					<span class="text-muted-foreground shrink-0 text-xs whitespace-nowrap">
						{item.rules.length}
						{item.rules.length === 1 ? 'target' : 'targets'}
					</span>
				{/if}
			</span>
			{#if item.description}
				<span
					class="text-muted-foreground col-start-3 min-w-0 truncate text-xs"
					title={item.description}
				>
					{item.description}
				</span>
			{/if}
		</div>
	{:else}
		<div class="flex min-w-0 items-center gap-2 pl-5">
			<span class="size-6 shrink-0" aria-hidden="true"></span>
			<span
				class="{targetIcon(item.targetType)} text-muted-foreground size-4 shrink-0"
				aria-hidden="true"
			></span>
			<span
				class="min-w-0 truncate {item.rule.active ? '' : 'text-muted-foreground'}"
				title={item.rule.targetLabel}
			>
				{item.rule.targetLabel}
			</span>
		</div>
	{/if}
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, Item>)}
	{@const item = row.original}
	{#if item.kind === 'group'}
		<div class="relative">
			{#if item.rules.length && row.getIsExpanded()}
				<span
					class="bg-border pointer-events-none absolute top-7 -bottom-4 left-[calc(0.75rem-0.5px)] w-px"
					aria-hidden="true"
				></span>
			{/if}
			<div class="flex min-w-0 items-start gap-2">
				<div class="min-w-0 flex-1">{@render nameCell(row)}</div>
				<div class="-my-2 -mr-2 shrink-0">{@render rowActions(item)}</div>
			</div>
			<div class="mt-0.5 pl-14">{@render statusCell(item)}</div>
			{#if item.rules.length}
				<div class="pl-8">{@render mobileChannels(item)}</div>
			{/if}
		</div>
	{:else}
		<div class="relative pl-8">
			<span
				class="border-border pointer-events-none absolute -top-4 left-[calc(0.75rem-0.5px)] h-7 w-3.5 rounded-bl-md border-b border-l"
				aria-hidden="true"
			></span>
			{#if !isLastChild(row)}
				<span
					class="bg-border pointer-events-none absolute top-0 -bottom-4 left-[calc(0.75rem-0.5px)] w-px"
					aria-hidden="true"
				></span>
			{/if}
			<div class="flex min-w-0 items-center gap-2">
				<span
					class="{targetIcon(item.targetType)} text-muted-foreground size-4 shrink-0"
					aria-hidden="true"
				></span>
				<span
					class="min-w-0 truncate {item.rule.active ? '' : 'text-muted-foreground'}"
					title={item.rule.targetLabel}
				>
					{item.rule.targetLabel}
				</span>
				<span class="text-muted-foreground ml-1 shrink-0 text-xs">{@render statusCell(item)}</span>
				<div class="-my-2 -mr-2 ml-auto shrink-0">{@render rowActions(item)}</div>
			</div>
			{@render mobileChannels(item)}
		</div>
	{/if}
{/snippet}

{#snippet mobileChannels(item: Item)}
	<div class="mt-3 grid grid-cols-5">
		{#each CHANNELS as channel (channel.key)}
			<div class="flex min-w-0 flex-col items-center gap-1.5">
				<span class="text-muted-foreground max-w-full truncate text-[11px] leading-4">
					{channel.label}
				</span>
				{@render channelCell({ item, channel })}
			</div>
		{/each}
	</div>
{/snippet}

{#snippet statusCell(item: Item)}
	{#if item.kind === 'group'}
		{@const watching = item.rules.filter((rule) => rule.active).length}
		{@const gone = item.rules.length - watching}
		<span class="text-muted-foreground text-xs whitespace-nowrap">
			{#if !item.rules.length}
				None Watched
			{:else}
				{watching} Watched{gone ? ` · ${gone} Gone` : ''}
			{/if}
		</span>
	{:else}
		<span class="flex items-center gap-2 whitespace-nowrap">
			<Dot tone={item.rule.active ? 'good' : 'muted'} />
			{item.rule.active ? 'Watching' : 'Target Gone'}
		</span>
	{/if}
{/snippet}

{#snippet channelCell({ item, channel }: { item: Item; channel: Channel })}
	{@const reason = cellBlock(channel, item.key)}
	{#if item.kind === 'group'}
		{@const state = groupState(item, channel.key)}
		{#if item.rules.length}
			<span class="flex justify-center {reason ? 'cursor-help' : ''}" title={reason || undefined}>
				<Checkbox
					checked={state === true}
					indeterminate={state === 'some'}
					disabled={Boolean(reason)}
					aria-label="{channel.label} for every {item.label} target"
					onCheckedChange={() => void setGroupChannel(item, channel, state !== true)}
				/>
			</span>
		{/if}
	{:else}
		<span class="flex justify-center {reason ? 'cursor-help' : ''}" title={reason || undefined}>
			<Checkbox
				checked={item.rule[channel.key]}
				disabled={Boolean(reason)}
				aria-label="{channel.label} for {item.rule.targetLabel}"
				onCheckedChange={(value) => void setChannel(item.rule, channel, value === true)}
			/>
		</span>
	{/if}
{/snippet}

{#snippet rowActions(item: Item)}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {item.kind === 'group' ? item.label : item.rule.targetLabel}"
						{...props}
					>
						<span class="icon-[lucide--ellipsis] size-5" aria-hidden="true"></span>
					</Button>
				{/snippet}
			</DropdownMenu.Trigger>
			<DropdownMenu.Content
				align="end"
				class="w-52"
				onCloseAutoFocus={(event) => {
					if (dialog) event.preventDefault();
				}}
			>
				{#if item.kind === 'group'}
					<MenuAction
						label="Send Test…"
						icon="icon-[lucide--flask-conical]"
						blocked={block || (item.rules.length ? '' : 'Nothing to test yet')}
						onSelect={() =>
							(dialog = {
								kind: 'test',
								templateKey: item.templateKey,
								targetKey: item.rules[0]?.targetKey ?? ''
							})}
					/>
					<DropdownMenu.Separator />
					<MenuAction
						label="Remove All…"
						icon="icon-[lucide--trash-2]"
						destructive
						blocked={block || (item.rules.length ? '' : 'Nothing to remove')}
						onSelect={() => (dialog = { kind: 'removeAll', templateKey: item.templateKey })}
					/>
				{:else}
					{#if THRESHOLDS[item.rule.templateKey]}
						<MenuAction
							label="Thresholds…"
							icon="icon-[lucide--gauge]"
							blocked={block}
							onSelect={() => (dialog = { kind: 'thresholds', id: item.rule.id })}
						/>
					{/if}
					<MenuAction
						label="Send Test…"
						icon="icon-[lucide--flask-conical]"
						blocked={block || (item.rule.active ? '' : 'The target is gone')}
						onSelect={() =>
							(dialog = {
								kind: 'test',
								templateKey: item.rule.templateKey,
								targetKey: item.rule.targetKey
							})}
					/>
					<DropdownMenu.Separator />
					<MenuAction
						label="Remove…"
						icon="icon-[lucide--trash-2]"
						destructive
						blocked={block}
						onSelect={() => (dialog = { kind: 'remove', id: item.rule.id })}
					/>
				{/if}
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

<svelte:head><title>Notification Rules · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[mdi--format-list-checks] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Notifications</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Rules</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex w-full items-center gap-2 sm:w-auto">
			<BlockedButton
				label="Send Test…"
				icon="icon-[lucide--flask-conical]"
				variant="outline"
				class="flex-1 sm:flex-none"
				reason={block || (config === null ? 'Loading…' : '')}
				onclick={() => (dialog = { kind: 'test', templateKey: '', targetKey: '' })}
			/>
			<BlockedButton
				label="Add Rule"
				icon="icon-[lucide--plus]"
				class="flex-1 sm:flex-none"
				reason={block ||
					(config === null ? 'Loading…' : missing ? '' : 'Every event already watches everything')}
				onclick={() => (dialog = { kind: 'add' })}
			/>
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={loading}
				onclick={() => void load()}
				aria-label="Refresh rules"
			>
				<span
					class="icon-[lucide--refresh-cw] size-4"
					class:animate-spin={loading}
					aria-hidden="true"
				></span>
			</Button>
		</div>
	</header>

	{#if failed}
		<div
			class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
			role="status"
		>
			<span
				class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
				aria-hidden="true"
			></span>
			<p class="min-w-0 flex-1">
				{config ? 'The rules couldn’t be refreshed.' : 'The rules couldn’t be loaded.'}
			</p>
			<Button variant="outline" size="sm" disabled={loading} onclick={() => void load()}>
				Try Again
			</Button>
		</div>
	{/if}

	<DataTable
		data={groups ?? []}
		{columns}
		getRowId={(item) => item.key}
		getRowLabel={(item) => (item.kind === 'group' ? item.label : item.rule.targetLabel)}
		getSubRows={(item) => item.children}
		globalFilterFn={(row, _columnId, value) =>
			searchText(row.original).includes(String(value).trim().toLocaleLowerCase())}
		initialPageSize={50}
		pageSizeOptions={[25, 50, 100]}
		columnWidths={{
			status: '9rem',
			uiEnabled: '4.5rem',
			ntfyEnabled: '4.5rem',
			pushoverEnabled: '4.5rem',
			emailEnabled: '4.5rem',
			discordEnabled: '4.5rem',
			actions: '3.5rem'
		}}
		columnClasses={{
			...Object.fromEntries(
				CHANNELS.map((channel) => [channel.key, '[&:has([role=checkbox])]:pr-2'])
			),
			actions: 'pr-3'
		}}
		loading={groups === null && !failed}
		searchPlaceholder="Search events or targets…"
		fullWidthSearch
		emptyMessage="No events to watch on this node yet."
		{mobileRow}
	/>
</div>

{#if dialog?.kind === 'add' && config}
	<RuleAdd {config} {transports} onClose={() => (dialog = null)} onSaved={accept} />
{:else if dialog?.kind === 'test' && config}
	<RuleTest
		{config}
		templateKey={dialog.templateKey}
		targetKey={dialog.targetKey}
		onClose={() => (dialog = null)}
	/>
{:else if dialog?.kind === 'removeAll' && groups}
	{@const group = groups.find(
		(entry) => entry.templateKey === (dialog as { templateKey: string }).templateKey
	)}
	{#if group}
		<Confirm
			title="Remove Every {group.label} Rule?"
			icon="icon-[lucide--trash-2]"
			action="Remove All"
			busy="Removing…"
			destructive
			onConfirm={() => removeAll(group)}
			onClose={() => (dialog = null)}
		>
			<span class="block">
				Sylve stops sending {group.label} notifications for all {group.rules.length}
				{group.rules.length === 1 ? 'target' : 'targets'}. Add Rule brings them back.
			</span>
		</Confirm>
	{/if}
{:else if dialog && current && config}
	{@const rule = current}
	{#if dialog.kind === 'thresholds'}
		<Thresholds
			{rule}
			template={config.templates.find((template) => template.key === rule.templateKey)}
			onClose={() => (dialog = null)}
			onSaved={accept}
		/>
	{:else if dialog.kind === 'remove'}
		<Confirm
			title="Remove {rule.templateLabel} for {rule.targetLabel}?"
			icon="icon-[lucide--trash-2]"
			action="Remove Rule"
			busy="Removing…"
			destructive
			onConfirm={() => remove(rule)}
			onClose={() => (dialog = null)}
		>
			<span class="block">Sylve stops sending these notifications. Add Rule brings it back.</span>
		</Confirm>
	{/if}
{/if}
