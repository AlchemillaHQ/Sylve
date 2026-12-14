<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import Panel from '$lib/components/zen/Dashboard/Panel.svelte';
	import { allowed } from '$lib/stores/permissions.svelte';
	import EditButton from '../../VMs/VM/EditButton.svelte';
	import Fact from '../../VMs/VM/Fact.svelte';
	import { editBlock, isRunning, networkLabel } from '../containers';
	import { getContainerPage } from './context';
	import SpecDialog from './SpecDialog.svelte';

	const page = getContainerPage();
	const { hostname, ocId } = page;

	let editing = $state(false);

	let container = $derived(page.container);
	let item = $derived(page.item);
	let live = $derived(page.live ?? undefined);
	let running = $derived(item ? isRunning(item) : false);
	let blocked = $derived(
		item ? editBlock(item, live, allowed('Guest.Config.Network', `/container/${ocId}`)) : ''
	);
</script>

{#snippet bar(className: string)}
	<span class="bg-muted block animate-pulse rounded-md {className}" aria-hidden="true"></span>
{/snippet}

{#if container && item}
	{@const network = container.network}
	{@const addresses = live?.ips.length ? live.ips : container.ip ? [container.ip] : []}
	<div class="grid gap-4">
		<Panel title="Network" icon="icon-[lucide--network]" divided>
			{#snippet aside()}
				<EditButton {blocked} onclick={() => (editing = true)} />
			{/snippet}
			<dl class="grid grid-cols-2 gap-x-6 gap-y-4 @3xl:grid-cols-4">
				<Fact label="Network">
					{networkLabel(item)}
					{#if network}
						<span class="text-muted-foreground text-xs">
							· {network.switchId ? 'Switch' : 'NAT'}
						</span>
					{/if}
				</Fact>
				{#if network}
					<Fact label="IPv4 Address">
						{#if addresses.length}
							<span class="block font-mono break-all">{addresses.join(', ')}</span>
						{:else}
							<span class="text-muted-foreground">
								{running ? 'None Assigned' : 'Automatic'}
							</span>
						{/if}
					</Fact>
					<Fact label="Hostname" value={container.hostname || container.name} mono />
					<Fact
						label="MAC Address"
						value={container.runtime?.macs.join(', ') || '—'}
						mono={Boolean(container.runtime?.macs.length)}
						muted={!container.runtime?.macs.length}
					/>
					<Fact label="Subnet" value={network.subnet || '—'} mono={Boolean(network.subnet)} />
					<Fact label="Gateway" value={network.gateway || '—'} mono={Boolean(network.gateway)} />
					{#if network.switchId && network.bridge}
						<Fact label="Bridge" value={network.bridge} mono />
					{/if}
				{:else}
					<Fact label="Addresses" value="The node’s own" class="col-span-full" />
				{/if}
			</dl>
		</Panel>

		<Panel title="Published Ports" icon="icon-[lucide--arrow-right-left]" divided>
			{#snippet aside()}
				<EditButton {blocked} onclick={() => (editing = true)} />
			{/snippet}
			{#if !network}
				<p class="text-muted-foreground text-sm">
					On the host network, the container’s services listen on the node’s ports directly.
				</p>
			{:else if network.switchId}
				<p class="text-muted-foreground text-sm">
					On a switch network, the container has its own address, so its ports aren’t published.
				</p>
			{:else if container.ports.length === 0}
				<p class="text-muted-foreground text-sm">
					None. The container is only reachable from the node and its network.
				</p>
			{:else}
				<div class="overflow-hidden rounded-md border">
					<table class="w-full text-left text-sm">
						<thead class="bg-muted text-muted-foreground text-xs">
							<tr>
								<th class="px-3 py-2 font-medium">Node</th>
								<th class="px-3 py-2 font-medium">Container</th>
								<th class="px-3 py-2 font-medium">Protocol</th>
							</tr>
						</thead>
						<tbody class="divide-y">
							{#each container.ports as port, index (index)}
								<tr>
									<td class="px-3 py-2 font-mono">
										{port.hostIp ? `${port.hostIp}:` : ''}{port.hostPort}
									</td>
									<td class="px-3 py-2 font-mono">{port.containerPort}</td>
									<td class="text-muted-foreground px-3 py-2">{port.protocol.toUpperCase()}</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{/if}
		</Panel>
	</div>

	{#if editing}
		<SpecDialog
			{hostname}
			{container}
			section="network"
			{running}
			onClose={() => (editing = false)}
			onSaved={() => void page.refresh()}
		/>
	{/if}
{:else}
	<div class="grid gap-4" role="status">
		<span class="sr-only">Loading the container</span>
		{#each [['Network', 'icon-[lucide--network]'], ['Published Ports', 'icon-[lucide--arrow-right-left]']] as [title, icon] (title)}
			<Panel {title} {icon} divided>
				<div class="flex gap-6">
					{#each [0, 1] as index (index)}
						<div class="grid gap-1.5">
							{@render bar('h-3 w-16')}
							{@render bar('h-4 w-24')}
						</div>
					{/each}
				</div>
			</Panel>
		{/each}
	</div>
{/if}
