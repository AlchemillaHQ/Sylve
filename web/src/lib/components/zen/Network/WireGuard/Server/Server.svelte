<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import { getInterfaces } from '$lib/api/network/iface';
	import { getSwitches } from '$lib/api/network/switch';
	import {
		deinitWireGuardServer,
		getWireGuardServer,
		setWireGuardServerEnabled,
		wireGuardServerPeers
	} from '$lib/api/network/wireguard';
	import { Badge } from '$lib/components/ui/badge/index.js';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import DataTable from '$lib/components/zen/DataTable/DataTable.svelte';
	import type { DataTableFeatures } from '$lib/components/zen/DataTable/features';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import type { APIResponse } from '$lib/types/common';
	import type { Iface } from '$lib/types/network/iface';
	import { emptySwitchList, isSwitchList } from '$lib/types/network/switch';
	import type { WireGuardServer, WireGuardServerPeer } from '$lib/types/network/wireguard';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { getEnabledServicesForHostname } from '$lib/utils/enabled-services';
	import { isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { formatUptime } from '$lib/utils/time';
	import { createColumnHelper, renderSnippet, type Row } from '@tanstack/svelte-table';
	import { useInterval, watch } from 'runed';
	import { onDestroy } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import ServiceNotice from '../../../Shares/iSCSI/ServiceNotice.svelte';
	import { errorCode } from '../../../Shares/shared';
	import { isList, nodeResource } from '../../DHCP/resources.svelte';
	import { firewallInterfaceChoices } from '../../Firewall/rules';
	import Config from './Config.svelte';
	import PeerEditor from './Peer.svelte';
	import Remove from '../Remove.svelte';
	import { NOT_SET_UP, peerStatus, requestError, SERVICE_OFF, type ServerData } from './server';
	import Settings from './Settings.svelte';

	let { data }: { data: ServerData } = $props();

	// svelte-ignore state_referenced_locally
	const initial = data;
	const hostname = initial.hostname;
	const lifetime = new AbortController();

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

	let result = $state.raw<WireGuardServer | APIResponse>(initial.server);
	let server = $state.raw<WireGuardServer | null>(
		isAPIResponse(initial.server) ? null : initial.server
	);
	let loading = $state(false);
	let toggling = $state(false);
	let busy = new SvelteSet<number>();
	let settings = $state<{ session: number } | null>(null);
	let editor = $state<{ session: number; peer?: WireGuardServerPeer } | null>(null);
	let config = $state.raw<WireGuardServerPeer | null>(null);
	let removing = $state.raw<{ peer: WireGuardServerPeer } | { server: WireGuardServer } | null>(
		null
	);
	let session = 0;

	let code = $derived(isAPIResponse(result) ? errorCode(result) : '');
	let serviceOff = $derived(code === SERVICE_OFF);
	let notSetUp = $derived(code === NOT_SET_UP);
	let failed = $derived(isAPIResponse(result) && !serviceOff && !notSetUp);
	let canModify = $derived(allowed('Sys.Modify', nodePath(hostname)));
	let firewallOn = $derived(getEnabledServicesForHostname(hostname).includes('firewall'));
	let masquerade = $derived(
		[
			['IPv4', server?.masqueradeIPv4Interface ?? ''],
			['IPv6', server?.masqueradeIPv6Interface ?? '']
		].filter(([, iface]) => iface)
	);
	let labels = $derived(
		new Map(
			firewallInterfaceChoices(
				interfaces.current,
				switches.current,
				masquerade.map(([, iface]) => iface)
			).map((choice) => [choice.value, choice.label])
		)
	);

	async function load() {
		if (loading) return;
		loading = true;
		try {
			const next = await getWireGuardServer({ hostname, signal: lifetime.signal });
			if (lifetime.signal.aborted) return;
			result = next;
			if (!isAPIResponse(next)) server = next;
			else if (errorCode(next) === NOT_SET_UP) server = null;
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			result = { status: 'error', message: 'wireguard_server_unreachable', error: '' };
		} finally {
			if (!lifetime.signal.aborted) loading = false;
		}
	}

	function refresh() {
		void load();
		for (const item of [interfaces, switches]) {
			if (!item.loading) void item.refetch();
		}
	}

	const interval = useInterval(() => (storage.idle ? 30_000 : 5_000), {
		callback: () => {
			if (storage.visible) void load();
		}
	});
	watch(
		[() => storage.visible, () => storage.idle],
		([visible, idle]) => {
			if (visible && !idle) void load();
		},
		{ lazy: true }
	);
	onDestroy(() => {
		lifetime.abort();
		interval.pause();
	});

	async function toggleServer(current: WireGuardServer) {
		if (toggling) return;
		toggling = true;
		const enabled = !current.enabled;
		const fallback = enabled
			? 'The server couldn’t be started.'
			: 'The server couldn’t be stopped.';
		try {
			const response = await setWireGuardServerEnabled(enabled, {
				hostname,
				signal: lifetime.signal
			});
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				toast.success(enabled ? 'Server started' : 'Server stopped', {
					position: 'bottom-center'
				});
			} else {
				toast.error(requestError(response, fallback), { position: 'bottom-center' });
			}
			await load();
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			toast.error(fallback, { position: 'bottom-center' });
		} finally {
			if (!lifetime.signal.aborted) toggling = false;
		}
	}

	async function togglePeer(peer: WireGuardServerPeer) {
		if (busy.has(peer.id)) return;
		busy.add(peer.id);
		const enabled = !peer.enabled;
		const fallback = enabled ? 'It couldn’t be enabled.' : 'It couldn’t be disabled.';
		try {
			const response = await wireGuardServerPeers.setEnabled(peer.id, enabled, {
				hostname,
				signal: lifetime.signal
			});
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				toast.success(`${peer.name} ${enabled ? 'enabled' : 'disabled'}`, {
					position: 'bottom-center'
				});
			} else {
				toast.error(requestError(response, fallback), { position: 'bottom-center' });
			}
			await load();
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			toast.error(fallback, { position: 'bottom-center' });
		} finally {
			busy.delete(peer.id);
		}
	}

	function openEditor(peer?: WireGuardServerPeer) {
		editor = { session: ++session, peer };
	}

	async function copyPublicKey(key: string) {
		await navigator.clipboard.writeText(key);
		toast.success('Public key copied', { position: 'bottom-center' });
	}

	const helper = createColumnHelper<DataTableFeatures, WireGuardServerPeer>();
	const columns = helper.columns([
		helper.accessor('name', {
			id: 'name',
			header: 'Name',
			cell: ({ row }) => renderSnippet(nameCell, row.original)
		}),
		helper.accessor((peer) => peer.clientIPs.join(' '), {
			id: 'addresses',
			header: 'Addresses',
			cell: ({ row }) => renderSnippet(networksCell, row.original.clientIPs)
		}),
		helper.accessor((peer) => peer.routableIPs.join(' '), {
			id: 'routed',
			header: 'Routed Networks',
			cell: ({ row }) => renderSnippet(routedCell, row.original)
		}),
		helper.accessor((peer) => peer.rx + peer.tx, {
			id: 'transfer',
			header: 'Transfer',
			sortDescFirst: true,
			cell: ({ row }) => renderSnippet(transferCell, row.original)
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

{#snippet dot(tone: 'good' | 'idle' | 'off')}
	<span
		class="size-2 shrink-0 rounded-full {tone === 'good'
			? 'bg-emerald-500'
			: tone === 'idle'
				? 'bg-amber-500'
				: 'bg-muted-foreground/50'}"
		aria-hidden="true"
	></span>
{/snippet}

{#snippet nameCell(peer: WireGuardServerPeer)}
	{@const status = peerStatus(peer)}
	<div class="grid grid-cols-[minmax(0,1fr)] justify-items-start">
		<button
			type="button"
			class="focus-visible:ring-ring text-zen-highlight-foreground max-w-full min-w-0 cursor-pointer truncate rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:outline-none"
			aria-label="{canModify ? 'Edit' : 'View'} {peer.name}"
			aria-haspopup="dialog"
			onclick={() => openEditor(peer)}
		>
			{peer.name}
		</button>
		<span class="text-muted-foreground flex min-w-0 items-center gap-2 text-xs">
			{@render dot(status.tone)}
			<span class="truncate">{status.label}</span>
		</span>
	</div>
{/snippet}

{#snippet networksCell(values: string[])}
	{#if values.length}
		<div class="grid grid-cols-[minmax(0,1fr)]">
			{#each values as value (value)}
				<span class="truncate font-mono text-xs" title={value}>{value}</span>
			{/each}
		</div>
	{:else}
		<span class="text-muted-foreground">—</span>
	{/if}
{/snippet}

{#snippet routedCell(peer: WireGuardServerPeer)}
	{#if peer.routableIPs.length}
		<div class="grid grid-cols-[minmax(0,1fr)] gap-0.5">
			{@render networksCell(peer.routableIPs)}
			{#if !peer.routeIPs}
				<span class="text-muted-foreground text-xs">No routes added</span>
			{/if}
		</div>
	{:else}
		<span class="text-muted-foreground">—</span>
	{/if}
{/snippet}

{#snippet transferCell(peer: WireGuardServerPeer)}
	<div class="grid text-xs tabular-nums">
		<span title="Received from {peer.name}"
			>↓ {formatBytesBinary(peer.rx, { fallback: '0 B' })}</span
		>
		<span class="text-muted-foreground" title="Sent to {peer.name}"
			>↑ {formatBytesBinary(peer.tx, { fallback: '0 B' })}</span
		>
	</div>
{/snippet}

{#snippet rowActions(peer: WireGuardServerPeer)}
	{@const changing = busy.has(peer.id) ? 'It’s being changed' : ''}
	<div class="flex justify-end">
		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button
						variant="ghost"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Actions for {peer.name}"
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
					if (editor || config || removing) event.preventDefault();
				}}
			>
				<MenuAction
					label={canModify ? 'Edit' : 'View Details'}
					icon={canModify ? 'icon-[lucide--pencil]' : 'icon-[lucide--eye]'}
					blocked={changing}
					onSelect={() => openEditor(peer)}
				/>
				<MenuAction
					label="Show Config"
					icon="icon-[lucide--qr-code]"
					blocked={peer.privateKey ? '' : 'Only people who can change WireGuard can see its keys'}
					onSelect={() => (config = peer)}
				/>
				{#if canModify}
					<MenuAction
						label={peer.enabled ? 'Disable' : 'Enable'}
						icon={peer.enabled ? 'icon-[lucide--circle-pause]' : 'icon-[lucide--circle-play]'}
						blocked={changing}
						onSelect={() => void togglePeer(peer)}
					/>
					<DropdownMenu.Separator />
					<MenuAction
						label="Delete"
						icon="icon-[lucide--trash-2]"
						destructive
						blocked={changing}
						onSelect={() => (removing = { peer })}
					/>
				{/if}
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
{/snippet}

{#snippet mobileRow(row: Row<DataTableFeatures, WireGuardServerPeer>)}
	{@const peer = row.original}
	<div class="flex min-w-0 items-start justify-between gap-3">
		<div class="grid min-w-0 flex-1 gap-1">
			{@render nameCell(peer)}
			<p class="text-muted-foreground truncate font-mono text-xs">{peer.clientIPs.join(', ')}</p>
		</div>
		{@render rowActions(peer)}
	</div>
{/snippet}

{#snippet fact(label: string)}
	<dt class="text-muted-foreground text-xs">{label}</dt>
{/snippet}

<svelte:head><title>WireGuard Server · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[simple-icons--wireguard] size-5"></span></span
			>
			<Breadcrumb.Root class="min-w-0">
				<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
					<Breadcrumb.Item>
						<span class="text-lg font-medium tracking-tight sm:text-xl">WireGuard</span>
					</Breadcrumb.Item>
					<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
					<Breadcrumb.Item class="min-w-0">
						<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
							<Breadcrumb.Page class="font-semibold">Server</Breadcrumb.Page>
						</h1>
					</Breadcrumb.Item>
				</Breadcrumb.List>
			</Breadcrumb.Root>
		</div>
		<div class="flex items-center gap-2">
			{#if server && canModify}
				{@const current = server}
				<Button class="h-9 gap-2" onclick={() => openEditor()}>
					<span class="icon-[lucide--plus] size-4" aria-hidden="true"></span>Add Peer
				</Button>
				<Button
					variant="outline"
					class="h-9 gap-2"
					onclick={() => (settings = { session: ++session })}
				>
					<span class="icon-[lucide--settings] size-4" aria-hidden="true"></span>Settings
				</Button>
				<DropdownMenu.Root>
					<DropdownMenu.Trigger>
						{#snippet child({ props })}
							<Button
								{...props}
								variant="outline"
								size="icon"
								class="size-9"
								aria-label="More server actions"
							>
								<span class="icon-[lucide--ellipsis] size-4" aria-hidden="true"></span>
							</Button>
						{/snippet}
					</DropdownMenu.Trigger>
					<DropdownMenu.Content align="end" class="w-56">
						<MenuAction
							label={current.enabled ? 'Stop Server' : 'Start Server'}
							icon={current.enabled ? 'icon-[lucide--circle-pause]' : 'icon-[lucide--circle-play]'}
							blocked={toggling ? 'It’s being changed' : ''}
							onSelect={() => void toggleServer(current)}
						/>
						<DropdownMenu.Separator />
						<MenuAction
							label="Remove Server"
							icon="icon-[lucide--trash-2]"
							destructive
							blocked={toggling ? 'It’s being changed' : ''}
							onSelect={() => (removing = { server: current })}
						/>
					</DropdownMenu.Content>
				</DropdownMenu.Root>
			{/if}
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={loading}
				onclick={refresh}
				aria-label="Refresh WireGuard server"
			>
				<span
					class="icon-[lucide--refresh-cw] size-4"
					class:animate-spin={loading}
					aria-hidden="true"
				></span>
			</Button>
		</div>
	</header>

	{#if serviceOff}
		<ServiceNotice message="WireGuard is off on this node." />
	{:else if failed}
		<div
			class="bg-card mb-4 flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
			role="status"
		>
			<span
				class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
				aria-hidden="true"
			></span>
			<p class="min-w-0 flex-1">
				{server
					? 'The server could not be refreshed. Showing the last loaded state.'
					: 'The server could not be loaded. Please try again.'}
			</p>
			<Button variant="outline" size="sm" disabled={loading} onclick={refresh}>Try Again</Button>
		</div>
	{/if}

	{#if notSetUp && !server}
		<div class="bg-card flex flex-col items-center gap-3 rounded-lg border px-6 py-10 text-center">
			<span class="icon-[simple-icons--wireguard] text-muted-foreground size-8" aria-hidden="true"
			></span>
			<div class="space-y-1">
				<p class="font-medium">No WireGuard Server Yet</p>
				<p class="text-muted-foreground max-w-md text-sm">
					Set one up to let laptops, phones and other sites connect to this node over an encrypted
					tunnel.
				</p>
			</div>
			{#if canModify}
				<Button class="h-9 gap-2" onclick={() => (settings = { session: ++session })}>
					<span class="icon-[lucide--plus] size-4" aria-hidden="true"></span>Set Up Server
				</Button>
			{:else}
				<p class="text-muted-foreground text-sm">You can’t set up a server on this node.</p>
			{/if}
		</div>
	{:else if server && !serviceOff}
		{@const current = server}
		<section class="bg-card mb-4 rounded-lg border p-4" aria-label="Server summary">
			<dl class="grid gap-x-6 gap-y-4 @xl:grid-cols-2 @4xl:grid-cols-3">
				<div class="min-w-0 space-y-1">
					{@render fact('Status')}
					<dd class="flex items-center gap-2">
						{@render dot(current.enabled ? 'good' : 'off')}
						<span class="min-w-0 truncate">
							<span class="font-medium">{current.enabled ? 'Running' : 'Stopped'}</span>
							{#if current.enabled && current.uptime > 0}
								<span class="text-muted-foreground">for {formatUptime(current.uptime)}</span>
							{/if}
						</span>
					</dd>
				</div>
				<div class="min-w-0 space-y-1">
					{@render fact('Listen Port')}
					<dd class="flex flex-wrap items-center gap-x-2">
						<span class="font-mono">UDP {current.port}</span>
						<Badge
							variant="outline"
							class="shrink-0 px-1.5 py-0 text-[10px] font-medium {current.allowWireGuardPort &&
							firewallOn
								? 'border-emerald-500/40 text-emerald-700 dark:text-emerald-400'
								: 'text-muted-foreground'}"
							title={current.allowWireGuardPort
								? 'A firewall rule lets peers reach this port'
								: 'Sylve doesn’t add a firewall rule for this port'}
						>
							{current.allowWireGuardPort ? 'Open' : 'Not Opened'}
						</Badge>
					</dd>
				</div>
				<div class="min-w-0 space-y-1">
					{@render fact('Addresses')}
					<dd class="grid grid-cols-[minmax(0,1fr)] font-mono text-sm">
						{#each current.addresses as address (address)}
							<span class="truncate" title={address}>{address}</span>
						{/each}
					</dd>
				</div>
				<div class="min-w-0 space-y-1">
					{@render fact('Public Key')}
					<dd class="flex min-w-0 items-center gap-1">
						<span class="truncate font-mono text-sm" title={current.publicKey}>
							{current.publicKey}
						</span>
						<Button
							variant="ghost"
							size="icon"
							class="size-7 shrink-0"
							aria-label="Copy the public key"
							onclick={() => void copyPublicKey(current.publicKey)}
						>
							<span class="icon-[lucide--copy] size-3.5" aria-hidden="true"></span>
						</Button>
					</dd>
				</div>
				<div class="min-w-0 space-y-1">
					{@render fact('Masquerade')}
					<dd class="grid grid-cols-[minmax(0,1fr)] text-sm">
						{#each masquerade as [family, iface] (family)}
							{@const label = labels.get(iface) ?? iface}
							<span class="truncate">
								{family} through {label}
								{#if label !== iface}
									<span class="text-muted-foreground font-mono text-xs">{iface}</span>
								{/if}
							</span>
						{:else}
							<span class="text-muted-foreground">Off</span>
						{/each}
					</dd>
				</div>
				<div class="min-w-0 space-y-1">
					{@render fact('Transfer')}
					<dd class="flex gap-4 text-sm tabular-nums">
						<span title="Received from peers"
							>↓ {formatBytesBinary(current.rx, { fallback: '0 B' })}</span
						>
						<span title="Sent to peers">↑ {formatBytesBinary(current.tx, { fallback: '0 B' })}</span
						>
					</dd>
				</div>
			</dl>
			{#if !firewallOn && (current.allowWireGuardPort || masquerade.length)}
				<p
					class="text-muted-foreground mt-4 flex items-start gap-2 border-t pt-3 text-xs"
					role="note"
				>
					<span class="icon-[lucide--info] mt-0.5 size-3.5 shrink-0" aria-hidden="true"></span>
					The firewall is off, so the port rule and masquerading do nothing until it’s on.
				</p>
			{/if}
		</section>

		<DataTable
			data={current.peers}
			{columns}
			getRowId={(peer) => String(peer.id)}
			getRowLabel={(peer) => peer.name}
			getRowClass={(peer) =>
				peer.enabled ? undefined : '[&>td:not(:first-child):not(:last-child)]:opacity-60'}
			initialSorting={[{ id: 'name', desc: false }]}
			initialPageSize={50}
			pageSizeOptions={[25, 50, 100]}
			columnWidths={{ transfer: '8rem', actions: '3.5rem' }}
			columnClasses={{ actions: 'pr-3' }}
			searchPlaceholder="Search peer names or addresses…"
			fullWidthSearch
			emptyMessage="No peers yet. Add one for each device or site that connects."
			{mobileRow}
		/>
	{/if}
</div>

{#if settings}
	{#key settings.session}
		<Settings
			{hostname}
			server={server ?? undefined}
			interfaces={interfaces.current}
			switches={switches.current}
			{firewallOn}
			onClose={() => (settings = null)}
			onSaved={() => void load()}
		/>
	{/key}
{/if}

{#if editor && server}
	{#key editor.session}
		<PeerEditor
			{hostname}
			{server}
			peer={editor.peer}
			readOnly={!canModify}
			onClose={() => (editor = null)}
			onSaved={() => void load()}
		/>
	{/key}
{/if}

{#if config && server}
	<Config
		{hostname}
		{server}
		peer={config}
		interfaces={interfaces.current}
		{labels}
		onClose={() => (config = null)}
	/>
{/if}

{#if removing}
	{#if 'peer' in removing}
		{@const peer = removing.peer}
		<Remove
			{hostname}
			title="Delete Peer"
			subject={peer.name}
			effect={peer.enabled
				? 'Its device can no longer connect, and any tunnel it has open closes.'
				: 'It’s disabled, so nothing that’s connected changes.'}
			action={(options) => wireGuardServerPeers.remove(peer.id, options)}
			missing="wireguard_server_peer_not_found"
			done="{peer.name} deleted"
			describeError={requestError}
			onClose={() => (removing = null)}
			onDone={() => void load()}
		/>
	{:else}
		{@const count = removing.server.peers.length}
		<Remove
			{hostname}
			title="Remove Server"
			subject="The WireGuard server"
			effect="{count === 1
				? 'Its peer is'
				: count
					? `Its ${count} peers are`
					: 'Its settings are'} removed with it, and every tunnel closes."
			action={deinitWireGuardServer}
			done="WireGuard server removed"
			describeError={requestError}
			onClose={() => (removing = null)}
			onDone={() => void load()}
		/>
	{/if}
{/if}
