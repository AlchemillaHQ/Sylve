<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { Button } from '$lib/components/ui/button/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import type { ContainerNetwork, UsedPort } from '$lib/types/container/container';
	import { nextFreePort, portConflict } from '$lib/utils/container/ports';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import type { Draft, Field, PortRow } from '../Create/create';

	let {
		id,
		draft = $bindable(),
		networks,
		usedPorts,
		hostAdmin,
		fixed = '',
		disabled = false,
		problem,
		touch
	}: {
		id: string;
		draft: Draft;
		networks: ContainerNetwork[];
		usedPorts: UsedPort[];
		hostAdmin: boolean;
		fixed?: string;
		disabled?: boolean;
		problem: (field: Field) => string;
		touch: (field: Field) => void;
	} = $props();

	let options = $derived([
		...networks.map((network) => ({
			value: network.name,
			label: network.name === 'default' ? 'Default' : network.name,
			detail: `${network.subnet} · ${network.switchId ? 'Switch' : 'NAT'}`,
			blocked: ''
		})),
		...(networks.some((network) => network.name === 'default')
			? []
			: [{ value: 'default', label: 'Default', detail: 'NAT, made on first use', blocked: '' }]),
		{
			value: 'host',
			label: 'Host Network',
			detail: 'The node’s own network',
			blocked: hostAdmin ? '' : 'Only node admins can use it'
		}
	]);
	let chosen = $derived(networks.find((network) => network.name === draft.network));
	let host = $derived(!fixed && draft.network === 'host');
	let publish = $derived(!host && !chosen?.switchId);

	function setNetwork(value: string) {
		draft.network = value;
		draft.ip = '';
		const next = networks.find((network) => network.name === value);
		if (value === 'host' || next?.switchId) draft.ports = [];
		if (value === 'host') draft.hostname = '';
		touch('network');
	}

	function conflict(port: PortRow): { text: string; free: number } | null {
		const number = Number(port.hostPort);
		if (!Number.isInteger(number) || number < 1) return null;
		const text = portConflict(usedPorts, port.protocol, number);
		if (!text) return null;
		const taken = draft.ports.map((entry) => Number(entry.hostPort));
		return { text, free: nextFreePort(usedPorts, port.protocol, number, taken) };
	}

	function addPort() {
		draft.ports.push({ protocol: 'tcp', hostIp: '', hostPort: '', containerPort: '' });
	}
</script>

{#if fixed}
	<FieldBlock
		id="{id}-network"
		label="Network"
		help="A stack’s containers share a network of their own and reach each other by name."
		labelFor={false}
	>
		<p class="bg-muted/40 rounded-md border px-3 py-2 text-sm">
			The stack’s own network, <span class="font-mono placeholder:font-sans">{fixed}</span>
		</p>
	</FieldBlock>
{:else}
	<FieldBlock
		id="{id}-network"
		label="Network"
		help="Default and other NAT networks give the container a private address and publish chosen ports on the node. Switch networks give it an address on that switch. The host network shares the node’s own."
		error={problem('network')}
	>
		<Select.Root type="single" value={draft.network} onValueChange={setNetwork} {disabled}>
			<Select.Trigger
				id="{id}-network"
				class="bg-background h-9 w-full dark:hover:bg-input/30"
				aria-invalid={problem('network') ? true : undefined}
			>
				<span class="truncate">
					{options.find((option) => option.value === draft.network)?.label ?? draft.network}
				</span>
			</Select.Trigger>
			<Select.Content class="z-60">
				{#each options as option (option.value)}
					<Select.Item value={option.value} label={option.label} disabled={Boolean(option.blocked)}>
						{option.label}
						<span class="text-muted-foreground ml-auto truncate pl-3 text-xs">
							{option.blocked || option.detail}
						</span>
					</Select.Item>
				{/each}
			</Select.Content>
		</Select.Root>
	</FieldBlock>
{/if}

{#if !host}
	<div class="grid gap-4 sm:grid-cols-2">
		<FieldBlock
			id="{id}-ip"
			label="IPv4 Address"
			help={chosen
				? `Leave it empty to get a free address in ${chosen.subnet}.`
				: 'Leave it empty to get a free address on the network.'}
			error={problem('ip')}
		>
			<Input
				id="{id}-ip"
				value={draft.ip}
				placeholder="Automatic"
				autocomplete="off"
				spellcheck={false}
				class="font-mono placeholder:font-sans"
				{disabled}
				oninput={(event) => (draft.ip = event.currentTarget.value)}
				onblur={() => touch('ip')}
				aria-invalid={problem('ip') ? true : undefined}
			/>
		</FieldBlock>
		<FieldBlock
			id="{id}-hostname"
			label="Hostname"
			help="The name the container uses for itself. Leave it empty to use the container’s name."
			error={problem('hostname')}
		>
			<Input
				id="{id}-hostname"
				value={draft.hostname}
				placeholder="Optional"
				autocomplete="off"
				spellcheck={false}
				{disabled}
				oninput={(event) => (draft.hostname = event.currentTarget.value)}
				onblur={() => touch('hostname')}
				aria-invalid={problem('hostname') ? true : undefined}
			/>
		</FieldBlock>
	</div>
{/if}

{#if publish}
	<FieldBlock
		id="{id}-ports"
		label="Published Ports"
		help="Ports on the node that forward to ports in the container. Listen On limits a port to one of the node’s addresses."
		error={problem('ports')}
		labelFor={false}
	>
		<div class="space-y-2">
			{#if draft.ports.length}
				<div
					class="text-muted-foreground grid grid-cols-[5rem_minmax(0,1fr)_minmax(0,1fr)_2.25rem] gap-2 text-xs sm:grid-cols-[5rem_minmax(0,1fr)_minmax(0,1fr)_minmax(0,1fr)_2.25rem]"
					aria-hidden="true"
				>
					<span>Protocol</span>
					<span>Host Port</span>
					<span>Container Port</span>
					<span class="hidden sm:block">Listen On</span>
				</div>
			{/if}
			{#each draft.ports as port, index (index)}
				{@const clash = conflict(port)}
				<div
					class="grid grid-cols-[5rem_minmax(0,1fr)_minmax(0,1fr)_2.25rem] items-center gap-2 sm:grid-cols-[5rem_minmax(0,1fr)_minmax(0,1fr)_minmax(0,1fr)_2.25rem]"
				>
					<Select.Root
						type="single"
						value={port.protocol}
						onValueChange={(value) => (draft.ports[index].protocol = value as PortRow['protocol'])}
						{disabled}
					>
						<Select.Trigger
							class="bg-background h-9 w-full dark:hover:bg-input/30"
							aria-label="Port {index + 1} protocol"
						>
							{port.protocol.toUpperCase()}
						</Select.Trigger>
						<Select.Content class="z-60">
							<Select.Item value="tcp" label="TCP">TCP</Select.Item>
							<Select.Item value="udp" label="UDP">UDP</Select.Item>
						</Select.Content>
					</Select.Root>
					<Input
						id="{id}-ports-{index}-host"
						value={port.hostPort}
						placeholder="Host"
						inputmode="numeric"
						autocomplete="off"
						class="font-mono placeholder:font-sans"
						{disabled}
						aria-label="Port {index + 1} on the node"
						oninput={(event) => (draft.ports[index].hostPort = event.currentTarget.value)}
						onblur={() => touch('ports')}
					/>
					<Input
						id="{id}-ports-{index}-container"
						value={port.containerPort}
						placeholder="Container"
						inputmode="numeric"
						autocomplete="off"
						class="font-mono placeholder:font-sans"
						{disabled}
						aria-label="Port {index + 1} in the container"
						oninput={(event) => (draft.ports[index].containerPort = event.currentTarget.value)}
						onblur={() => touch('ports')}
					/>
					<Input
						id="{id}-ports-{index}-address"
						value={port.hostIp}
						placeholder="All Addresses"
						autocomplete="off"
						spellcheck={false}
						class="hidden font-mono placeholder:font-sans sm:block"
						{disabled}
						aria-label="Port {index + 1} node address"
						oninput={(event) => (draft.ports[index].hostIp = event.currentTarget.value)}
						onblur={() => touch('ports')}
					/>
					<Button
						type="button"
						variant="outline"
						size="icon"
						class="size-9"
						{disabled}
						aria-label="Remove port {index + 1}"
						onclick={() => draft.ports.splice(index, 1)}
					>
						<span class="icon-[lucide--trash-2] size-4" aria-hidden="true"></span>
					</Button>
				</div>
				{#if clash}
					<p class="flex items-start gap-1.5 text-xs text-amber-600 dark:text-amber-400">
						<span class="icon-[lucide--triangle-alert] mt-px size-3.5 shrink-0" aria-hidden="true"
						></span>
						<span>
							{clash.text}
							<button
								type="button"
								class="font-medium underline underline-offset-2"
								{disabled}
								onclick={() => (draft.ports[index].hostPort = String(clash.free))}
							>
								Use {clash.free}
							</button>
						</span>
					</p>
				{/if}
			{:else}
				<p
					class="text-muted-foreground rounded-md border border-dashed px-3 py-4 text-center text-sm"
				>
					No published ports. The container is only reachable from the node and its network.
				</p>
			{/each}
			<Button
				type="button"
				variant="outline"
				size="sm"
				class="h-8 gap-1.5"
				{disabled}
				onclick={addPort}
			>
				<span class="icon-[lucide--plus] size-4" aria-hidden="true"></span>Add Port
			</Button>
		</div>
	</FieldBlock>
{:else}
	<p class="text-muted-foreground rounded-md border px-3 py-2.5 text-sm">
		{host
			? 'On the host network, the container’s services listen on the node’s ports directly.'
			: 'On a switch network, the container has its own address, so its ports aren’t published.'}
	</p>
{/if}
