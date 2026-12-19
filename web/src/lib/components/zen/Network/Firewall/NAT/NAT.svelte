<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { goto, replaceState } from '$app/navigation';
	import { storage } from '$lib';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import {
		bulkDeleteFirewallNATRules,
		deleteFirewallNATRule,
		getFirewallNATRuleCounters,
		getFirewallNATRules,
		reorderFirewallNATRules,
		updateFirewallNATRule
	} from '$lib/api/network/firewall';
	import { getInterfaces } from '$lib/api/network/iface';
	import { getNetworkObjectsResult } from '$lib/api/network/object';
	import { getStaticRouteFIBs, suggestStaticRoutesFromNATRule } from '$lib/api/network/route';
	import { getSwitches } from '$lib/api/network/switch';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button, buttonVariants } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Tabs from '$lib/components/ui/tabs/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import type { FirewallNATRuleCounter } from '$lib/types/network/firewall';
	import type { Iface } from '$lib/types/network/iface';
	import type { NetworkObject } from '$lib/types/network/object';
	import type { StaticRouteSuggestion } from '$lib/types/network/route';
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
	import { onDestroy, onMount, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import ServiceNotice from '../../../Shares/iSCSI/ServiceNotice.svelte';
	import { isList, nodeResource } from '../../DHCP/resources.svelte';
	import RouteEditor from '../../Routes/Editor.svelte';
	import { draftFromSuggestion, type Draft as RouteDraft } from '../../Routes/routes';
	import Delete from '../Delete.svelte';
	import { logsUrl } from '../Logs/logs';
	import Reorder from '../Reorder.svelte';
	import {
		DYNAMIC_ADDRESS,
		firewallInterfaceChoices,
		moved,
		objectSummary,
		ordered,
		protocolText,
		reorderRequest,
		summaryText,
		usesPorts,
		type Move
	} from '../rules';
	import Editor from './Editor.svelte';
	import {
		draftFrom,
		fieldError,
		fieldLabel,
		interfaceNames,
		isKind,
		KINDS,
		request,
		requestError,
		suggestionError,
		withKindOrder,
		type Kind,
		type NATData,
		type Rule
	} from './nat';
	import ReturnRoutes from './ReturnRoutes.svelte';

	let { data, kind: requested }: { data: NATData; kind: string | null } = $props();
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
			const result = await getFirewallNATRules(options);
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
		load: getFirewallNATRuleCounters,
		valid: isList<FirewallNATRuleCounter>,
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

	const startKind = untrack(() => requested);
	let tab = $state<Kind>(isKind(startKind) ? startKind : 'dnat');
	let objects = $state<NetworkObject[]>([]);
	let failed = $derived(initialFailure || Boolean(rules.error));
	let loading = $derived(rules.loading || interfaces.loading || switches.loading);
	let rows = $derived(ordered(rules.current));
	let byKind = $derived(
		Object.fromEntries(
			KINDS.map((entry) => [entry.value, rows.filter((rule) => rule.natType === entry.value)])
		) as Record<Kind, Rule[]>
	);
	let tabRows = $derived(byKind[tab]);
	let visibleCount = $derived(tabRows.filter((rule) => rule.visible).length);
	let positions = $derived(
		new Map(
			KINDS.flatMap((entry) => byKind[entry.value].map((rule, index) => [rule.id, index + 1]))
		)
	);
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
	let meta = $derived(KINDS.find((entry) => entry.value === tab) ?? KINDS[0]);
	let serviceOn = $derived(getEnabledServicesForHostname(hostname).includes('firewall'));
	let canModify = $derived(allowed('Sys.Modify', nodePath(hostname)));
	let busy = new SvelteSet<number>();
	let reordering = $state(false);
	let moving = $state<number | null>(null);
	let suggesting = $state<number | null>(null);
	let selection = $state<RowSelectionState>({});
	let selectedRows = $derived(tabRows.filter((rule) => selection[String(rule.id)]));
	let deleting = $state<Rule[] | null>(null);
	let editor = $state<{ session: number; rule?: Rule; copy?: Rule } | null>(null);
	let editorSession = 0;
	let choosing = $state.raw<{
		rule: Rule;
		suggestions: StaticRouteSuggestion[];
		fibs: number;
	} | null>(null);
	let returnRoute = $state.raw<{ session: number; preset: RouteDraft; fibs: number } | null>(null);

	function choose(next: string) {
		if (!isKind(next) || next === tab) return;
		tab = next;
		selection = {};
		const route = resolve('/[node]/network/firewall/nat', { node: hostname });
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		replaceState(`${route}?kind=${next}`, page.state);
	}

	onMount(() => {
		const linked = rules.current.find(
			(rule) => String(rule.id) === page.url.searchParams.get('rule')
		);
		if (!linked) return;
		tab = linked.natType;
		openEditor(linked);
	});

	function closeEditor() {
		editor = null;
		if (!page.url.searchParams.has('rule')) return;
		const route = resolve('/[node]/network/firewall/nat', { node: hostname });
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		replaceState(`${route}?kind=${tab}`, page.state);
	}

	function viewLog(rule: Rule) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(logsUrl(hostname, `nat:${rule.id}`));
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
		const draft = { ...draftFrom(rule, rule.natType), enabled };
		try {
			const response = await updateFirewallNATRule(rule.id, request(draft), {
				hostname,
				signal: lifetime.signal
			});
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				toast.success(`${rule.name} ${enabled ? 'enabled' : 'disabled'}`, {
					position: 'bottom-center'
				});
			} else {
				const found = fieldError(response, draft, objectsById, () => false);
				toast.error(found ? fallback : requestError(response, fallback), {
					description: found
						? `${fieldLabel(found.field, rule.natType)} (${found.message})`
						: undefined,
					position: 'bottom-center'
				});
			}
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			toast.error(fallback, { position: 'bottom-center' });
		}
		await changed();
		if (!lifetime.signal.aborted) busy.delete(rule.id);
	}

	async function move(rule: Rule, where: Move) {
		const ids = moved(byKind[rule.natType], rule.id, where);
		const order = ids && withKindOrder(rows, rule.natType, ids);
		if (!order || moving !== null) return;
		moving = rule.id;
		const fallback = 'The order couldn’t be saved.';
		try {
			const response = await reorderFirewallNATRules(reorderRequest(order), {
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

	function openRoute(suggestion: StaticRouteSuggestion, fibs: number) {
		choosing = null;
		returnRoute = { session: ++editorSession, preset: draftFromSuggestion(suggestion), fibs };
	}

	async function suggestRoute(rule: Rule) {
		if (suggesting !== null) return;
		suggesting = rule.id;
		const fallback = 'No return route could be worked out.';
		try {
			const options = { hostname, signal: lifetime.signal };
			const [result, fibCount] = await Promise.all([
				suggestStaticRoutesFromNATRule(rule.id, options),
				getStaticRouteFIBs(options).catch(() => null)
			]);
			if (lifetime.signal.aborted) return;
			const fibs = typeof fibCount === 'number' ? fibCount : 1;
			if (!Array.isArray(result)) {
				toast.error(suggestionError(result), { position: 'bottom-center' });
			} else if (result.length === 0) {
				toast.error(fallback, { position: 'bottom-center' });
			} else if (result.length === 1) {
				openRoute(result[0], fibs);
			} else {
				choosing = { rule, suggestions: result, fibs };
			}
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			toast.error(fallback, { position: 'bottom-center' });
		} finally {
			if (!lifetime.signal.aborted) suggesting = null;
		}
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

	function objectName(objectId: number): string {
		return objectsById.get(objectId)?.name ?? `Object ${objectId}`;
	}

	function addressText(objectId: number | null, raw: string): string {
		if (objectId !== null) return objectName(objectId);
		const value = raw.trim();
		return !value || value.toLowerCase() === 'any' ? 'Any' : value;
	}

	function portText(objectId: number | null, raw: string): string {
		if (objectId !== null) return objectName(objectId);
		return raw.trim();
	}

	function ports(objectId: number | null, raw: string): string {
		const text = portText(objectId, raw);
		if (!text) return '';
		return `${objectId === null && !/[,:]/.test(text) ? 'Port' : 'Ports'} ${text}`;
	}

	function interfaceText(rule: Rule): string {
		return interfaceNames(rule)
			.map((name) => labels.get(name) ?? name)
			.join(', ');
	}

	function translation(rule: Rule): string {
		if (rule.natType === 'dnat') return addressText(rule.dnatTargetObjId, rule.dnatTargetRaw);
		if (rule.translateMode === 'interface') return 'Interface Address';
		return addressText(rule.translateToObjId, rule.translateToRaw);
	}

	function translationExtras(rule: Rule): string[] {
		const objectTarget =
			rule.natType === 'dnat'
				? rule.dnatTargetObjId !== null
				: rule.translateMode === 'address' && rule.translateToObjId !== null;
		return [
			rule.natType === 'dnat' && usesPorts(rule.protocol)
				? ports(rule.redirectPortObjId, rule.redirectPortsRaw)
				: '',
			objectTarget && rule.targetAddressScope === 'private' ? 'Private Only' : '',
			objectTarget && rule.targetAddressScope === 'public' ? 'Public Only' : '',
			objectTarget && rule.targetHandling === 'round_robin' ? 'Round Robin' : '',
			rule.natType === 'dnat' && rule.passRedirectedTraffic ? 'Pass' : ''
		].filter(Boolean);
	}

	function describe(rule: Rule): string {
		const service = [
			protocolText(rule),
			usesPorts(rule.protocol) ? portText(rule.dstPortObjId, rule.dstPortsRaw) : ''
		]
			.filter(Boolean)
			.join(' ');
		const from =
			rule.natType === 'dnat'
				? service || addressText(rule.destObjId, rule.destRaw)
				: addressText(rule.sourceObjId, rule.sourceRaw);
		const to = [translation(rule), ...translationExtras(rule)].join(' · ');
		const link = rule.natType === 'dnat' ? 'to' : 'as';
		return [interfaceText(rule), `${from} ${link} ${to}`].filter(Boolean).join(' · ');
	}

	function searchText(rule: Rule): string {
		return [
			rule.name,
			rule.description,
			protocolText(rule),
			...[...rule.ingressInterfaces, ...rule.egressInterfaces].flatMap((name) => [
				name,
				labels.get(name) ?? ''
			]),
			addressText(rule.sourceObjId, rule.sourceRaw),
			addressText(rule.destObjId, rule.destRaw),
			portText(rule.dstPortObjId, rule.dstPortsRaw),
			translation(rule),
			...translationExtras(rule),
			rule.policyRoutingEnabled ? rule.policyRouteGateway : ''
		]
			.join(' ')
			.toLocaleLowerCase();
	}

	function moveBlock(rule: Rule, edge: 'top' | 'bottom'): string {
		if (!rule.visible) return MANAGED;
		if (moving !== null) return 'The order is being saved';
		const visible = byKind[rule.natType].filter((entry) => entry.visible);
		if (visible[edge === 'top' ? 0 : visible.length - 1]?.id === rule.id) {
			return edge === 'top' ? 'It’s already at the top' : 'It’s already at the bottom';
		}
		return '';
	}

	function routeBlock(rule: Rule): string {
		if (!rule.policyRoutingEnabled) return 'It doesn’t use policy routing';
		if (!/^wgc\d+$/.test(rule.egressInterfaces[0] ?? '')) {
			return 'Its interface uses the main routing table';
		}
		if (suggesting !== null) return 'A return route is being worked out';
		return '';
	}

	const helper = createColumnHelper<DataTableFeatures, Rule>();

	function columnsFor(kind: Kind) {
		return helper.columns([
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
				id: 'translation',
				header: kind === 'dnat' ? 'Forward To' : 'Translate To',
				cell: ({ row }) => renderSnippet(translationCell, row.original)
			}),
			helper.display({
				id: 'actions',
				header: () => renderSnippet(actionsHeader, undefined),
				cell: ({ row }) => renderSnippet(rowActions, row.original),
				enableSorting: false,
				enableGlobalFilter: false
			})
		]);
	}

	const columns = Object.fromEntries(
		KINDS.map((entry) => [entry.value, columnsFor(entry.value)])
	) as Record<Kind, ReturnType<typeof columnsFor>>;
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
					if (editor || deleting || suggesting !== null) event.preventDefault();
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
					blocked={rule.log ? '' : 'Log is off for this rule'}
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
					{#if rule.natType !== 'dnat'}
						<MenuAction
							label="Add Return Route"
							icon="icon-[mdi--routes]"
							blocked={routeBlock(rule)}
							onSelect={() => void suggestRoute(rule)}
						/>
					{/if}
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
		{#if rule.description}
			<span class="text-muted-foreground max-w-full truncate text-xs" title={rule.description}>
				{rule.description}
			</span>
		{/if}
	</div>
{/snippet}

{#snippet interfacesCell(rule: Rule)}
	{@const names = interfaceNames(rule)}
	{@const named = names.filter((name) => (labels.get(name) ?? name) !== name)}
	{@const routed = rule.natType !== 'dnat' && rule.policyRoutingEnabled}
	<div class="grid grid-cols-[minmax(0,1fr)]">
		<span class="flex min-w-0 items-center gap-1.5 text-sm">
			<span
				class="{rule.natType === 'dnat'
					? 'icon-[lucide--arrow-down-left]'
					: rule.natType === 'binat'
						? 'icon-[lucide--arrow-right-left]'
						: 'icon-[lucide--arrow-up-right]'} text-muted-foreground size-3.5 shrink-0"
				aria-hidden="true"
			></span>
			<span class="truncate">{names.length ? interfaceText(rule) : '—'}</span>
		</span>
		{#if routed}
			<span class="text-muted-foreground flex min-w-0 items-baseline gap-2 text-xs">
				<span class="shrink-0">Routed via</span>
				<span class="truncate font-mono" title={rule.policyRouteGateway}
					>{rule.policyRouteGateway}</span
				>
			</span>
		{:else if named.length}
			<span class="text-muted-foreground truncate font-mono text-xs">{named.join(', ')}</span>
		{/if}
	</div>
{/snippet}

{#snippet address(objectId: number | null, raw: string, extras: string[])}
	{@const value = raw.trim()}
	{@const any = objectId === null && (!value || value.toLowerCase() === 'any')}
	{@const dynamic = objectId === null ? DYNAMIC_ADDRESS.exec(value) : null}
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
		{#if extras.length}
			<span class="text-muted-foreground truncate text-xs" title={extras.join(' · ')}
				>{extras.join(' · ')}</span
			>
		{:else if objectId !== null}
			{@render summary(objectsById.get(objectId))}
		{:else if dynamic}
			<span class="text-muted-foreground truncate text-xs">
				Address of {labels.get(dynamic[1]) ?? dynamic[1]}
			</span>
		{/if}
	</div>
{/snippet}

{#snippet sourceCell(rule: Rule)}
	{@render address(rule.sourceObjId, rule.sourceRaw, [])}
{/snippet}

{#snippet destinationCell(rule: Rule)}
	{@render address(
		rule.destObjId,
		rule.destRaw,
		[
			protocolText(rule),
			rule.natType === 'dnat' && usesPorts(rule.protocol)
				? ports(rule.dstPortObjId, rule.dstPortsRaw)
				: ''
		].filter(Boolean)
	)}
{/snippet}

{#snippet translationCell(rule: Rule)}
	{#if rule.natType !== 'dnat' && rule.translateMode === 'interface'}
		<div class="grid grid-cols-[minmax(0,1fr)]">
			<span class="truncate text-sm">Interface Address</span>
		</div>
	{:else if rule.natType === 'dnat'}
		{@render address(rule.dnatTargetObjId, rule.dnatTargetRaw, translationExtras(rule))}
	{:else}
		{@render address(rule.translateToObjId, rule.translateToRaw, translationExtras(rule))}
	{/if}
{/snippet}

{#snippet hitsCell(rule: Rule)}
	{@const counter = hits.get(rule.id)}
	{#if !rule.visible}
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
			<dt class="text-muted-foreground">Interfaces</dt>
			<dd class="mt-1">{@render interfacesCell(rule)}</dd>
		</div>
		<div class="min-w-0">
			<dt class="text-muted-foreground">
				{rule.natType === 'dnat' ? 'Forward To' : 'Translate To'}
			</dt>
			<dd class="mt-1">{@render translationCell(rule)}</dd>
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

<svelte:head><title>NAT Rules · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[mdi--swap-horizontal-bold] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">Firewall</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">NAT Rules</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			{#if canModify}
				<Button class="h-9 gap-2" onclick={() => openEditor()}>
					<span class="icon-[lucide--plus] size-4" aria-hidden="true"></span>
					<span class="sm:hidden">New Rule</span><span class="hidden sm:inline"
						>New {meta.noun}</span
					>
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
				aria-label="Refresh NAT rules"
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
					? 'NAT rules could not be refreshed. Showing the last successful list.'
					: 'NAT rules could not be loaded. Please try again.'}
			</p>
			<Button variant="outline" size="sm" disabled={loading} onclick={refresh}>Try Again</Button>
		</div>
	{/if}
	{#if !failed || rows.length > 0}
		<Tabs.Root value={tab} onValueChange={choose} class="gap-0">
			<Tabs.List class="mb-4 w-full sm:w-auto">
				{#each KINDS as entry (entry.value)}
					<Tabs.Trigger value={entry.value} class="gap-1 px-1 text-xs sm:gap-2 sm:px-3 sm:text-sm">
						<span class="{entry.icon} hidden size-4 sm:inline-block" aria-hidden="true"></span>
						{entry.label}
						{#if byKind[entry.value].length}
							<span class="text-muted-foreground text-xs tabular-nums"
								>{byKind[entry.value].length}</span
							>
						{/if}
					</Tabs.Trigger>
				{/each}
			</Tabs.List>
			{#each KINDS as entry (entry.value)}
				<Tabs.Content value={entry.value} tabindex={-1}>
					{#if tab === entry.value}
						<DataTable
							data={byKind[entry.value]}
							columns={columns[entry.value]}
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
							columnWidths={{ order: '3rem', hits: '5.5rem', actions: '3.5rem' }}
							columnClasses={{ actions: 'pr-3' }}
							{loading}
							searchPlaceholder="Search names, interfaces, addresses or ports…"
							fullWidthSearch
							emptyMessage={entry.empty}
							toolbar={canModify && selectedRows.length > 0 ? bulkActions : undefined}
							{mobileRow}
						/>
					{/if}
				</Tabs.Content>
			{/each}
		</Tabs.Root>
	{/if}
</div>

{#if editor}
	{#key editor.session}
		<Editor
			{hostname}
			kind={tab}
			rule={editor.rule}
			copy={editor.copy}
			rows={tabRows}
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
		summary={describe}
		remove={deleteFirewallNATRule}
		removeMany={bulkDeleteFirewallNATRules}
		missing="firewall_nat_rule_not_found"
		effect={tab === 'dnat'
			? {
					one: 'Traffic it forwarded is left to the other rules, or isn’t forwarded.',
					many: 'Traffic they forwarded is left to the other rules, or isn’t forwarded.'
				}
			: {
					one: 'Traffic it translated is left to the other rules, or isn’t translated.',
					many: 'Traffic they translated is left to the other rules, or isn’t translated.'
				}}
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
		rows={tabRows}
		help="PF checks these rules from top to bottom and uses the first one that matches."
		summary={describe}
		save={async (ids, options) => {
			const order = withKindOrder(rows, tab, ids);
			if (order) return await reorderFirewallNATRules(reorderRequest(order), options);
			return { status: 'error', message: 'stale', error: 'firewall_nat_rule_conflict' };
		}}
		stale={['firewall_nat_rule_conflict', 'firewall_nat_rule_not_found']}
		describeError={requestError}
		onClose={() => (reordering = false)}
		onDone={changed}
	/>
{/if}

{#if choosing}
	<ReturnRoutes
		rule={choosing.rule.name}
		suggestions={choosing.suggestions}
		onPick={(suggestion) => choosing && openRoute(suggestion, choosing.fibs)}
		onClose={() => (choosing = null)}
	/>
{/if}

{#if returnRoute}
	{#key returnRoute.session}
		<RouteEditor
			{hostname}
			preset={returnRoute.preset}
			interfaces={interfaces.current}
			switches={switches.current}
			{objects}
			fibs={returnRoute.fibs}
			onClose={() => (returnRoute = null)}
			onSaved={() => {}}
		/>
	{/key}
{/if}
