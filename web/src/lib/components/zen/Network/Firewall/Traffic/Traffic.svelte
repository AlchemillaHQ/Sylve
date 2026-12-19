<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { goto, replaceState } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { storage } from '$lib';
	import {
		bulkDeleteFirewallTrafficRules,
		deleteFirewallTrafficRule,
		getFirewallTrafficRuleCounters,
		getFirewallTrafficRules,
		reorderFirewallTrafficRules,
		updateFirewallTrafficRule
	} from '$lib/api/network/firewall';
	import { getInterfaces } from '$lib/api/network/iface';
	import { getNetworkObjectsResult } from '$lib/api/network/object';
	import { getSwitches } from '$lib/api/network/switch';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button, buttonVariants } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import type { FirewallTrafficRuleCounter } from '$lib/types/network/firewall';
	import type { Iface } from '$lib/types/network/iface';
	import type { NetworkObject } from '$lib/types/network/object';
	import { emptySwitchList, isSwitchList } from '$lib/types/network/switch';
	import { cn } from '$lib/utils.js';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { getEnabledServicesForHostname } from '$lib/utils/enabled-services';
	import { isRequestCancellation } from '$lib/utils/http';
	import {
		createColumnHelper,
		renderSnippet,
		type Row,
		type RowSelectionState
	} from '@tanstack/svelte-table';
	import { useInterval, watch } from 'runed';
	import { onDestroy, onMount } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import ServiceNotice from '../../../Shares/iSCSI/ServiceNotice.svelte';
	import { isList, nodeResource } from '../../DHCP/resources.svelte';
	import Delete from '../Delete.svelte';
	import { logsUrl } from '../Logs/logs';
	import Reorder from '../Reorder.svelte';
	import Editor from './Editor.svelte';
	import {
		DYNAMIC_ADDRESS,
		firewallInterfaceChoices,
		moved,
		objectSummary,
		summaryText,
		ordered,
		isICMP,
		protocolText,
		reorderRequest,
		usesPorts,
		type Move
	} from '../rules';
	import {
		draftFrom,
		interfaceNames,
		request,
		requestError,
		ruleSummary,
		type Rule,
		type TrafficData
	} from './traffic';

	let { data }: { data: TrafficData } = $props();
	// svelte-ignore state_referenced_locally
	const initial = data;
	const hostname = initial.hostname;
	const lifetime = new AbortController();
	const MANAGED = 'Sylve manages this rule';
	const compact = new Intl.NumberFormat(undefined, {
		notation: 'compact',
		maximumFractionDigits: 1
	});
	let initialFailure = $state(!Array.isArray(initial.rules));

	const rules = nodeResource({
		hostname,
		lifetime: lifetime.signal,
		load: async (options) => {
			const result = await getFirewallTrafficRules(options);
			if (Array.isArray(result)) initialFailure = false;
			return result;
		},
		valid: isList<Rule>,
		initial: initial.rules,
		fallback: [],
		fresh: initial.fresh.rules
	});
	const counters = nodeResource({
		hostname,
		lifetime: lifetime.signal,
		load: getFirewallTrafficRuleCounters,
		valid: isList<FirewallTrafficRuleCounter>,
		initial: null,
		fallback: [],
		fresh: false
	});
	const interfaces = nodeResource({
		hostname,
		lifetime: lifetime.signal,
		load: getInterfaces,
		valid: isList<Iface>,
		initial: initial.interfaces,
		fallback: [],
		fresh: initial.fresh.interfaces,
		cache: 'network-interfaces'
	});
	const switches = nodeResource({
		hostname,
		lifetime: lifetime.signal,
		load: (options) => getSwitches(options.hostname, options.signal),
		valid: isSwitchList,
		initial: initial.switches,
		fallback: emptySwitchList(),
		fresh: initial.fresh.switches,
		cache: 'network-switches'
	});

	let objects = $state<NetworkObject[]>([]);
	let failed = $derived(initialFailure || Boolean(rules.error));
	let loading = $derived(rules.loading || interfaces.loading || switches.loading);
	let rows = $derived(ordered(rules.current));
	let visibleCount = $derived(rows.filter((rule) => rule.visible).length);
	let positions = $derived(new Map(rows.map((rule, index) => [rule.id, index + 1])));
	let hits = $derived(new Map(counters.current.map((counter) => [counter.id, counter])));
	let objectsById = $derived(new Map(objects.map((object) => [object.id, object])));
	let labels = $derived(
		new Map(
			firewallInterfaceChoices(
				interfaces.current,
				switches.current,
				rows.flatMap((rule) => [...rule.ingressInterfaces, ...rule.egressInterfaces])
			).map((choice) => [choice.value, choice.label])
		)
	);
	let serviceOn = $derived(getEnabledServicesForHostname(hostname).includes('firewall'));
	let canModify = $derived(allowed('Sys.Modify', nodePath(hostname)));
	let busy = new SvelteSet<number>();
	let reordering = $state(false);
	let moving = $state<number | null>(null);
	let selection = $state<RowSelectionState>({});
	let selectedRows = $derived(rows.filter((rule) => selection[String(rule.id)]));
	let deleting = $state<Rule[] | null>(null);
	let editor = $state<{ session: number; rule?: Rule; copy?: Rule } | null>(null);
	let editorSession = 0;

	onMount(() => {
		const linked = rows.find((rule) => String(rule.id) === page.url.searchParams.get('rule'));
		if (linked) openEditor(linked);
	});

	function closeEditor() {
		editor = null;
		if (page.url.searchParams.has('rule')) {
			replaceState(resolve('/[node]/network/firewall/traffic', { node: hostname }), page.state);
		}
	}

	function viewLog(rule: Rule) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(logsUrl(hostname, `traffic:${rule.id}`));
	}

	function openEditor(rule?: Rule, copy?: Rule) {
		if (rule && busy.has(rule.id)) return;
		editor = { session: ++editorSession, rule, copy };
	}

	async function loadObjects() {
		const result = await getNetworkObjectsResult({ hostname, signal: lifetime.signal }).catch(
			() => null
		);
		if (!lifetime.signal.aborted && Array.isArray(result)) objects = result;
	}

	function refresh() {
		for (const item of [rules, counters, interfaces, switches]) {
			if (!item.loading) void item.refetch();
		}
	}

	function reload() {
		refresh();
		void loadObjects();
	}

	async function changed() {
		await Promise.all([rules.refetch(), counters.refetch()]);
	}

	async function toggle(rule: Rule) {
		if (busy.has(rule.id)) return;
		busy.add(rule.id);
		const enabled = !rule.enabled;
		const fallback = enabled ? 'It couldn’t be enabled.' : 'It couldn’t be disabled.';
		try {
			const response = await updateFirewallTrafficRule(
				rule.id,
				request({ ...draftFrom(rule), enabled }),
				{
					hostname,
					signal: lifetime.signal
				}
			);
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				toast.success(`${rule.name} ${enabled ? 'enabled' : 'disabled'}`, {
					position: 'bottom-center'
				});
			} else {
				toast.error(requestError(response, fallback), { position: 'bottom-center' });
			}
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			toast.error(fallback, { position: 'bottom-center' });
		}
		await changed();
		if (!lifetime.signal.aborted) busy.delete(rule.id);
	}

	async function move(rule: Rule, where: Move) {
		const ids = moved(rows, rule.id, where);
		if (!ids || moving !== null) return;
		moving = rule.id;
		const fallback = 'The order couldn’t be saved.';
		try {
			const response = await reorderFirewallTrafficRules(reorderRequest(ids), {
				hostname,
				signal: lifetime.signal
			});
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				toast.success(`${rule.name} moved`, { position: 'bottom-center' });
			} else {
				toast.error(requestError(response, fallback), { position: 'bottom-center' });
			}
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			toast.error(fallback, { position: 'bottom-center' });
		}
		await changed();
		if (!lifetime.signal.aborted) moving = null;
	}

	void loadObjects();
	const interval = useInterval(() => (storage.idle ? 120_000 : 30_000), {
		callback: () => {
			if (storage.visible) refresh();
		}
	});
	const counterInterval = useInterval(5_000, {
		callback: () => {
			if (serviceOn && storage.visible && !storage.idle && !counters.loading) {
				void counters.refetch();
			}
		}
	});
	watch(
		[() => storage.visible, () => storage.idle],
		([visible, idle]) => {
			if (visible && !idle) refresh();
		},
		{ lazy: true }
	);
	onDestroy(() => {
		lifetime.abort();
		interval.pause();
		counterInterval.pause();
	});

	function addressText(objectId: number | null, raw: string): string {
		if (objectId !== null) return objectsById.get(objectId)?.name ?? `Object ${objectId}`;
		const value = raw.trim();
		return !value || value.toLowerCase() === 'any' ? 'Any' : value;
	}

	function portText(objectId: number | null, raw: string): string {
		if (objectId !== null) return objectsById.get(objectId)?.name ?? `Object ${objectId}`;
		return raw.trim();
	}

	function searchText(rule: Rule): string {
		return [
			rule.name,
			rule.description,
			rule.rawPF,
			ruleSummary(rule),
			rule.kind === 'standard' ? protocolText(rule) : '',
			...interfaceNames(rule).flatMap((name) => [name, labels.get(name) ?? '']),
			addressText(rule.sourceObjId, rule.sourceRaw),
			addressText(rule.destObjId, rule.destRaw),
			portText(rule.srcPortObjId, rule.srcPortsRaw),
			portText(rule.dstPortObjId, rule.dstPortsRaw)
		]
			.join(' ')
			.toLocaleLowerCase();
	}

	function moveBlock(rule: Rule, edge: 'top' | 'bottom'): string {
		if (!rule.visible) return MANAGED;
		if (moving !== null) return 'The order is being saved';
		const visible = rows.filter((entry) => entry.visible);
		if (visible[edge === 'top' ? 0 : visible.length - 1]?.id === rule.id) {
			return edge === 'top' ? 'It’s already at the top' : 'It’s already at the bottom';
		}
		return '';
	}

	const helper = createColumnHelper<DataTableFeatures, Rule>();
	const columns = helper.columns([
		helper.accessor((rule) => positions.get(rule.id) ?? 0, {
			id: 'order',
			header: '#',
			sortFn: 'basic',
			enableGlobalFilter: false,
			cell: ({ row }) => renderSnippet(orderCell, row.original)
		}),
		helper.display({
			id: 'hits',
			header: 'Hits',
			cell: ({ row }) => renderSnippet(hitsCell, row.original)
		}),
		helper.accessor((rule) => rule.name, {
			id: 'name',
			header: 'Name',
			sortFn: 'text',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.display({
			id: 'action',
			header: 'Action',
			cell: ({ row }) => renderSnippet(actionCell, row.original)
		}),
		helper.display({
			id: 'interfaces',
			header: 'Interfaces',
			cell: ({ row }) => renderSnippet(interfacesCell, row.original)
		}),
		helper.display({
			id: 'source',
			header: 'Source',
			cell: ({ row }) => renderSnippet(sourceCell, row.original)
		}),
		helper.display({
			id: 'destination',
			header: 'Destination',
			cell: ({ row }) => renderSnippet(destinationCell, row.original)
		}),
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

{#snippet rowActions(rule: Rule)}
	{@const managed = !rule.visible}
	{@const changing = busy.has(rule.id) ? 'It’s being changed' : ''}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {rule.name}"
						{...props}
					>
						<span class="icon-[lucide--ellipsis] size-5" aria-hidden="true"></span>
					</Button>
				{/snippet}
			</DropdownMenu.Trigger>
			<DropdownMenu.Content
				align="end"
				class="w-56"
				onCloseAutoFocus={(event) => {
					if (editor || deleting) event.preventDefault();
				}}
			>
				<MenuAction
					label={canModify && !managed ? 'Edit' : 'View Details'}
					icon={canModify && !managed ? 'icon-[lucide--pencil]' : 'icon-[lucide--eye]'}
					blocked={changing}
					onSelect={() => openEditor(rule)}
				/>
				<MenuAction
					label="View Log"
					icon="icon-[lucide--scroll-text]"
					blocked={rule.kind === 'advanced'
						? 'Advanced PF rules aren’t logged here'
						: rule.log
							? ''
							: 'Log is off for this rule'}
					onSelect={() => viewLog(rule)}
				/>
				{#if canModify}
					<MenuAction
						label="Duplicate"
						icon="icon-[lucide--copy]"
						blocked={managed ? MANAGED : ''}
						onSelect={() => openEditor(undefined, rule)}
					/>
					<MenuAction
						label={rule.enabled ? 'Disable' : 'Enable'}
						icon={rule.enabled ? 'icon-[lucide--circle-pause]' : 'icon-[lucide--circle-play]'}
						blocked={managed ? MANAGED : changing}
						onSelect={() => void toggle(rule)}
					/>
					<DropdownMenu.Separator />
					<MenuAction
						label="Move to Top"
						icon="icon-[lucide--arrow-up-to-line]"
						blocked={moveBlock(rule, 'top')}
						onSelect={() => void move(rule, 'top')}
					/>
					<MenuAction
						label="Move Up"
						icon="icon-[lucide--arrow-up]"
						blocked={moveBlock(rule, 'top')}
						onSelect={() => void move(rule, 'up')}
					/>
					<MenuAction
						label="Move Down"
						icon="icon-[lucide--arrow-down]"
						blocked={moveBlock(rule, 'bottom')}
						onSelect={() => void move(rule, 'down')}
					/>
					<MenuAction
						label="Move to Bottom"
						icon="icon-[lucide--arrow-down-to-line]"
						blocked={moveBlock(rule, 'bottom')}
						onSelect={() => void move(rule, 'bottom')}
					/>
					<DropdownMenu.Separator />
					<MenuAction
						label="Delete"
						icon="icon-[lucide--trash-2]"
						destructive
						blocked={managed ? MANAGED : changing}
						onSelect={() => (deleting = [rule])}
					/>
				{/if}
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet dash(reason: string)}
	<span class="text-muted-foreground" title={reason}>—<span class="sr-only">{reason}</span></span>
{/snippet}

{#snippet tag(text: string)}
	<span class="text-muted-foreground shrink-0 rounded border px-1.5 text-[11px] leading-4"
		>{text}</span
	>
{/snippet}

{#snippet summary(object: NetworkObject | undefined)}
	{@const parts = objectSummary(object)}
	<span class="text-muted-foreground truncate text-xs" title={summaryText(parts) || undefined}>
		{#if parts.value}<span class="font-mono">{parts.value}</span
			>{/if}{#if parts.value && parts.note}
			·
		{/if}{parts.note}
	</span>
{/snippet}

{#snippet orderCell(rule: Rule)}
	<span class="text-muted-foreground tabular-nums">{positions.get(rule.id)}</span>
{/snippet}

{#snippet nameCell(rule: Rule)}
	{@const note =
		rule.description ||
		(rule.kind === 'advanced' ? (rule.rawPF.split('\n').find((line) => line.trim()) ?? '') : '')}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<span class="flex max-w-full min-w-0 items-center gap-2">
			<button
				type="button"
				class="focus-visible:ring-ring text-zen-highlight-foreground max-w-full min-w-0 cursor-pointer truncate rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
				aria-label="{canModify && rule.visible ? 'Edit' : 'View'} {rule.name}"
				aria-haspopup="dialog"
				onclick={() => openEditor(rule)}
			>
				{rule.name}
			</button>
			{#if !rule.visible}{@render tag('Managed')}{/if}
			{#if !rule.enabled}{@render tag('Disabled')}{/if}
			{#if busy.has(rule.id) || moving === rule.id}
				<span class="text-muted-foreground flex shrink-0 items-center gap-1 text-[11px] leading-4">
					<span class="icon-[lucide--loader-circle] size-3 animate-spin" aria-hidden="true"
					></span>Saving…
				</span>
			{/if}
		</span>
		{#if note}
			<span
				class="text-muted-foreground max-w-full truncate text-xs {rule.description
					? ''
					: 'font-mono'}"
				title={note}
			>
				{note}
			</span>
		{/if}
	</div>
{/snippet}

{#snippet actionCell(rule: Rule)}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		{#if rule.kind === 'advanced'}
			{@const lines = rule.rawPF.split('\n').filter((line) => line.trim()).length}
			<span class="flex min-w-0 items-center gap-1.5 text-sm">
				<span
					class="icon-[lucide--code] size-4 shrink-0 {rule.enabled
						? 'text-amber-600 dark:text-amber-400'
						: 'text-muted-foreground'}"
					aria-hidden="true"
				></span>
				<span class="truncate">Advanced PF</span>
			</span>
			<span class="text-muted-foreground truncate text-xs">
				{lines === 1 ? '1 line' : `${lines} lines`}
			</span>
		{:else}
			{@const pass = rule.action !== 'block'}
			{@const extras = [
				rule.quick ? 'Quick' : '',
				rule.log ? 'Log' : '',
				pass && rule.statePolicy === 'none' ? 'No State' : '',
				!pass && rule.blockResponse === 'return' ? 'Return' : ''
			].filter(Boolean)}
			<span class="flex min-w-0 items-center gap-1.5 text-sm">
				<span
					class="{pass
						? 'icon-[lucide--circle-check]'
						: 'icon-[lucide--ban]'} size-4 shrink-0 {!rule.enabled
						? 'text-muted-foreground'
						: pass
							? 'text-emerald-600 dark:text-emerald-400'
							: 'text-red-600 dark:text-red-400'}"
					aria-hidden="true"
				></span>
				<span class="truncate">{pass ? 'Pass' : 'Block'}</span>
			</span>
			{#if extras.length}
				<span class="text-muted-foreground truncate text-xs" title={extras.join(' · ')}
					>{extras.join(' · ')}</span
				>
			{/if}
		{/if}
	</div>
{/snippet}

{#snippet interfacesCell(rule: Rule)}
	{#if rule.kind === 'advanced'}
		{@render dash('Set in its PF rules')}
	{:else}
		{@const names = interfaceNames(rule)}
		{@const named = names.filter((name) => (labels.get(name) ?? name) !== name)}
		<div class="grid grid-cols-[minmax(0,1fr)]">
			<span class="flex min-w-0 items-center gap-1.5 text-sm">
				<span
					class="{rule.direction === 'out'
						? 'icon-[lucide--arrow-up-right]'
						: 'icon-[lucide--arrow-down-left]'} text-muted-foreground size-3.5 shrink-0"
					aria-hidden="true"
				></span>
				<span class="truncate">
					{names.length
						? names.map((name) => labels.get(name) ?? name).join(', ')
						: 'Any Interface'}
				</span>
			</span>
			<span class="text-muted-foreground flex min-w-0 items-baseline gap-2 text-xs">
				<span class="shrink-0">{rule.direction === 'out' ? 'Outbound' : 'Inbound'}</span>
				{#if named.length}
					<span class="truncate font-mono">{named.join(', ')}</span>
				{/if}
			</span>
		</div>
	{/if}
{/snippet}

{#snippet endpoint(
	rule: Rule,
	objectId: number | null,
	raw: string,
	portObjectId: number | null,
	portsRaw: string,
	service: string,
	detail: string
)}
	{#if rule.kind === 'advanced'}
		{@render dash('Set in its PF rules')}
	{:else}
		{@const value = raw.trim()}
		{@const any = objectId === null && (!value || value.toLowerCase() === 'any')}
		{@const dynamic = objectId === null ? DYNAMIC_ADDRESS.exec(value) : null}
		{@const ports = usesPorts(rule.protocol) ? portText(portObjectId, portsRaw) : ''}
		<div class="grid grid-cols-[minmax(0,1fr)]">
			{#if objectId !== null}
				{@const object = objectsById.get(objectId)}
				<span class="truncate text-sm" title={summaryText(objectSummary(object)) || undefined}>
					{object?.name ?? `Object ${objectId}`}
				</span>
			{:else if any}
				<span class="truncate text-sm">Any</span>
			{:else}
				<span class="truncate font-mono text-sm" title={value}>{value}</span>
			{/if}
			{#if service || ports || detail}
				<span class="text-muted-foreground flex min-w-0 items-baseline gap-2 text-xs">
					{#if service}
						<span class="shrink-0">{service}{ports || detail ? ' ·' : ''}</span>
					{/if}
					{#if ports}
						<span class="shrink-0"
							>{portObjectId === null && !/[,:]/.test(ports) ? 'Port' : 'Ports'}</span
						>
						<span class="truncate {portObjectId === null ? 'font-mono' : ''}" title={ports}
							>{ports}</span
						>
					{/if}
					{#if detail}
						<span class="truncate font-mono" title={detail}>{detail}</span>
					{/if}
				</span>
			{:else if objectId !== null}
				{@render summary(objectsById.get(objectId))}
			{:else if dynamic}
				<span class="text-muted-foreground truncate text-xs">
					Address of {labels.get(dynamic[1]) ?? dynamic[1]}
				</span>
			{/if}
		</div>
	{/if}
{/snippet}

{#snippet sourceCell(rule: Rule)}
	{@render endpoint(
		rule,
		rule.sourceObjId,
		rule.sourceRaw,
		rule.srcPortObjId,
		rule.srcPortsRaw,
		'',
		''
	)}
{/snippet}

{#snippet destinationCell(rule: Rule)}
	{@render endpoint(
		rule,
		rule.destObjId,
		rule.destRaw,
		rule.dstPortObjId,
		rule.dstPortsRaw,
		protocolText(rule),
		isICMP(rule.protocol) ? rule.icmpTypes.join(', ') : ''
	)}
{/snippet}

{#snippet hitsCell(rule: Rule)}
	{@const counter = hits.get(rule.id)}
	{#if rule.kind === 'advanced'}
		{@render dash('Advanced PF rules aren’t counted')}
	{:else if !rule.visible}
		{@render dash('Rules managed by Sylve aren’t counted')}
	{:else if counter}
		<div class="grid grid-cols-[minmax(0,1fr)]">
			<span
				class="truncate text-sm tabular-nums"
				title="{counter.packets.toLocaleString()} packets"
			>
				{compact.format(counter.packets)}
			</span>
			<span class="text-muted-foreground truncate text-xs tabular-nums">
				{formatBytesBinary(counter.bytes)}
			</span>
		</div>
	{:else}
		{@render dash('Not counted yet')}
	{/if}
{/snippet}

{#snippet bulkActions()}
	{@const blocked =
		selectedRows.length > 1024
			? 'Pick at most 1024 rules'
			: selectedRows.some((rule) => busy.has(rule.id))
				? 'Some of them are being changed'
				: ''}
	{#if blocked}
		<Tooltip.Root delayDuration={500}>
			<Tooltip.Trigger
				type="button"
				aria-disabled="true"
				class={cn(
					buttonVariants({ variant: 'outline', size: 'sm' }),
					'text-destructive h-9 cursor-help gap-2 opacity-50 aria-disabled:pointer-events-auto'
				)}
			>
				<span class="icon-[lucide--trash-2] size-4" aria-hidden="true"></span>
				Delete Selected ({selectedRows.length})
				<span class="sr-only">: {blocked}</span>
			</Tooltip.Trigger>
			<Tooltip.Content side="top" sideOffset={6} class="max-w-64 text-left"
				>{blocked}</Tooltip.Content
			>
		</Tooltip.Root>
	{:else}
		<Button
			variant="outline"
			size="sm"
			class="text-destructive h-9 gap-2"
			onclick={() => (deleting = selectedRows)}
		>
			<span class="icon-[lucide--trash-2] size-4" aria-hidden="true"></span>
			Delete Selected ({selectedRows.length})
		</Button>
	{/if}
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, Rule>)}
	{@const rule = row.original}
	<div class="mb-3 flex min-w-0 items-start gap-2">
		<span class="text-muted-foreground mt-0.5 shrink-0 text-xs tabular-nums">
			#{positions.get(rule.id)}
		</span>
		<div class="min-w-0 flex-1">{@render nameCell(rule)}</div>
		<div class="-my-2 -mr-2 shrink-0">{@render rowActions(rule)}</div>
	</div>
	<dl class="grid grid-cols-2 gap-3 text-xs">
		<div class="min-w-0">
			<dt class="text-muted-foreground">Action</dt>
			<dd class="mt-1">{@render actionCell(rule)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Interfaces</dt>
			<dd class="mt-1">{@render interfacesCell(rule)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Source</dt>
			<dd class="mt-1">{@render sourceCell(rule)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Destination</dt>
			<dd class="mt-1">{@render destinationCell(rule)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">Hits</dt>
			<dd class="mt-1">{@render hitsCell(rule)}</dd>
		</div>
	</dl>
{/snippet}

<svelte:head><title>Traffic Rules · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"
				><span class="icon-[mdi--transit-connection-horizontal] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Firewall</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Traffic Rules</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			{#if canModify}
				<Button class="h-9 gap-2" onclick={() => openEditor()}>
					<span class="icon-[lucide--plus] size-4" aria-hidden="true"></span>New Rule
				</Button>
				{#if visibleCount < 2 || moving !== null}
					{@const reason =
						moving !== null ? 'The order is being saved' : 'There’s nothing to reorder yet'}
					<Tooltip.Root delayDuration={500}>
						<Tooltip.Trigger
							type="button"
							aria-disabled="true"
							class={cn(
								buttonVariants({ variant: 'outline' }),
								'h-9 cursor-help gap-2 opacity-50 aria-disabled:pointer-events-auto'
							)}
						>
							<span class="icon-[lucide--arrow-up-down] size-4" aria-hidden="true"></span>Reorder
							<span class="sr-only">: {reason}</span>
						</Tooltip.Trigger>
						<Tooltip.Content side="bottom" sideOffset={6} class="max-w-64 text-left">
							{reason}
						</Tooltip.Content>
					</Tooltip.Root>
				{:else}
					<Button variant="outline" class="h-9 gap-2" onclick={() => (reordering = true)}>
						<span class="icon-[lucide--arrow-up-down] size-4" aria-hidden="true"></span>Reorder
					</Button>
				{/if}
			{/if}
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={loading}
				onclick={reload}
				aria-label="Refresh traffic rules"
			>
				<span
					class="icon-[lucide--refresh-cw] size-4"
					class:animate-spin={loading}
					aria-hidden="true"
				></span>
			</Button>
		</div>
	</header>
	{#if !serviceOn}
		<ServiceNotice message="The firewall is off, so these rules are checked but not enforced." />
	{/if}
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
				{rows.length > 0
					? 'Traffic rules could not be refreshed. Showing the last successful list.'
					: 'Traffic rules could not be loaded. Please try again.'}
			</p>
			<Button variant="outline" size="sm" disabled={loading} onclick={refresh}>Try Again</Button>
		</div>
	{/if}
	{#if !failed || rows.length > 0}
		<DataTable
			data={rows}
			{columns}
			getRowId={(rule) => String(rule.id)}
			getRowLabel={(rule) => rule.name}
			getRowClass={(rule) =>
				rule.enabled ? undefined : '[&>td:not(:first-child):not(:last-child)]:opacity-60'}
			globalFilterFn={(row, _columnId, value) =>
				searchText(row.original).includes(String(value).trim().toLocaleLowerCase())}
			initialSorting={[{ id: 'order', desc: false }]}
			bind:selection
			selectable={canModify}
			selectionBlock={(rule) => (rule.visible ? '' : MANAGED)}
			initialPageSize={50}
			pageSizeOptions={[25, 50, 100]}
			columnWidths={{
				order: '3rem',
				hits: '5.5rem',
				action: '8rem',
				actions: '3.5rem'
			}}
			columnClasses={{ actions: 'pr-3' }}
			{loading}
			searchPlaceholder="Search names, interfaces, addresses or ports…"
			fullWidthSearch
			emptyMessage="There are no traffic rules on this node yet."
			toolbar={canModify && selectedRows.length > 0 ? bulkActions : undefined}
			{mobileRow}
		/>
	{/if}
</div>

{#if editor}
	{#key editor.session}
		<Editor
			{hostname}
			rule={editor.rule}
			copy={editor.copy}
			{rows}
			interfaces={interfaces.current}
			switches={switches.current}
			{objects}
			readOnly={!canModify}
			onClose={closeEditor}
			onSaved={changed}
		/>
	{/key}
{/if}

{#if deleting}
	<Delete
		{hostname}
		rules={deleting}
		summary={ruleSummary}
		remove={deleteFirewallTrafficRule}
		removeMany={bulkDeleteFirewallTrafficRules}
		missing="firewall_traffic_rule_not_found"
		effect={{
			one: 'Traffic it matched is left to the other rules.',
			many: 'Traffic they matched is left to the other rules.'
		}}
		warning={visibleCount <= deleting.length
			? 'With no rules left, Sylve adds back Allow Inbound All and Allow Outbound All, which let all traffic through.'
			: ''}
		describeError={requestError}
		onClose={() => (deleting = null)}
		onDone={(deleted) => {
			selection = Object.fromEntries(
				Object.entries(selection).filter(([id]) => !deleted.includes(Number(id)))
			);
			void changed();
		}}
	/>
{/if}

{#if reordering}
	<Reorder
		{hostname}
		{rows}
		help="PF checks the rules from top to bottom. The last matching rule decides, unless a matching rule is Quick, which decides at once."
		summary={ruleSummary}
		save={(ids, options) => reorderFirewallTrafficRules(reorderRequest(ids), options)}
		stale={['firewall_traffic_rule_conflict', 'firewall_traffic_rule_not_found']}
		describeError={requestError}
		onClose={() => (reordering = false)}
		onDone={changed}
	/>
{/if}
