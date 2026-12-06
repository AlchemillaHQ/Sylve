<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { getDynamicDNSEntries } from '$lib/api/services/dynamic-dns';
	import QRCode from '$lib/components/custom/QRCode.svelte';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import * as Tabs from '$lib/components/ui/tabs/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { Iface } from '$lib/types/network/iface';
	import type { WireGuardServer, WireGuardServerPeer } from '$lib/types/network/wireguard';
	import { canvasToPNGDownload } from '$lib/utils/img';
	import { generatePeerConfig, getWireGuardSubnets } from '$lib/utils/network/wireguard';
	import { stringToTextDownload } from '$lib/utils/string';
	import { Debounced, watch } from 'runed';
	import { onDestroy, onMount, untrack } from 'svelte';
	import { prefersReducedMotion } from 'svelte/motion';
	import { fade } from 'svelte/transition';
	import { toast } from 'svelte-sonner';
	import { hostPort, interfaceEndpoints, lines, type EndpointChoice } from './server';

	let {
		hostname,
		server,
		peer,
		interfaces,
		labels,
		onClose
	}: {
		hostname: string;
		server: WireGuardServer;
		peer: WireGuardServerPeer;
		interfaces: Iface[];
		labels: Map<string, string>;
		onClose: () => void;
	} = $props();

	const id = $props.id();
	const lifetime = new AbortController();
	const context = untrack(() => server);
	const target = untrack(() => peer);
	const tunnel = getWireGuardSubnets(context).join('\n');
	const everything = '0.0.0.0/0\n::/0';

	const browserEndpoint = hostPort(window.location.hostname, context.port);
	const hostEndpoints = interfaceEndpoints(
		untrack(() => interfaces),
		untrack(() => labels),
		context.port,
		[context.masqueradeIPv4Interface, context.masqueradeIPv6Interface]
	);

	let endpoint = $state(browserEndpoint);
	let dns = $state('1.1.1.1');
	let allowedIPs = $state(tunnel);
	let keepAlive = $state(true);
	let view = $state<'qr' | 'text'>('qr');
	let dynamicDNS = $state.raw<EndpointChoice[]>([]);
	let suggestions = $derived(
		[
			...dynamicDNS,
			...hostEndpoints,
			{ value: browserEndpoint, label: 'Address in Your Browser', detail: '' }
		].filter(
			(choice, index, all) =>
				all.findIndex((other) => other.value.toLowerCase() === choice.value.toLowerCase()) === index
		)
	);
	let config = $derived(
		generatePeerConfig(
			context,
			target,
			lines(dns.replaceAll(',', '\n')),
			endpoint.trim(),
			lines(allowedIPs),
			keepAlive
		)
	);
	const settled = new Debounced(() => config, 250);
	let qr = $state.raw({ value: untrack(() => config), version: 0 });
	const file = `WireGuard-${target.name.replace(/[^A-Za-z0-9._-]+/g, '-')}`;

	watch(
		() => settled.current,
		(value) => {
			if (value !== qr.value) qr = { value, version: qr.version + 1 };
		},
		{ lazy: true }
	);

	onDestroy(() => lifetime.abort());

	onMount(async () => {
		const entries = await getDynamicDNSEntries(hostname, lifetime.signal).catch(() => null);
		if (lifetime.signal.aborted || !Array.isArray(entries)) return;
		dynamicDNS = entries
			.filter((entry) => entry.enabled && entry.hostname.trim())
			.map((entry) => ({
				value: hostPort(entry.hostname.trim(), context.port),
				label: 'Dynamic DNS',
				detail: ''
			}));
	});

	async function copy() {
		await navigator.clipboard.writeText(config);
		toast.success('Config copied', { position: 'bottom-center' });
	}
</script>

{#snippet hint(label: string, description: string)}
	{@const helpId = `${id}-${label.toLowerCase().replace(/[^a-z0-9]+/g, '-')}-help`}
	<span id={helpId} class="sr-only">{description}</span>
	<Tooltip.Root delayDuration={150}>
		<Tooltip.Trigger
			type="button"
			aria-label="Help for {label}"
			aria-describedby={helpId}
			class="text-muted-foreground hover:text-foreground focus-visible:ring-ring inline-flex size-5 shrink-0 items-center justify-center rounded-sm focus-visible:ring-2 focus-visible:outline-none"
		>
			<span class="icon-[lucide--circle-help] size-3.5" aria-hidden="true"></span>
		</Tooltip.Trigger>
		<Tooltip.Content
			side="top"
			align="end"
			sideOffset={6}
			class="z-60 max-w-72 text-left leading-5"
		>
			{description}
		</Tooltip.Content>
	</Tooltip.Root>
{/snippet}

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open) onClose();
	}}
>
	<Dialog.Content
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 sm:max-w-3xl"
		showCloseButton={false}
	>
		<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
			<Dialog.Header class="min-w-0 text-left">
				<Dialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
					<span
						class="icon-[lucide--qr-code] text-zen-highlight-foreground size-5 shrink-0"
						aria-hidden="true"
					></span>
					<span class="min-w-0 break-all">Config for {target.name}</span>
				</Dialog.Title>
				<Dialog.Description class="sr-only">
					A WireGuard config the peer’s device can import, as a QR code or text.
				</Dialog.Description>
			</Dialog.Header>
			<Dialog.Close>
				{#snippet child({ props })}
					<Button {...props} variant="ghost" size="icon" class="size-9 shrink-0">
						<span class="icon-[lucide--x] size-5" aria-hidden="true"></span>
						<span class="sr-only">Close</span>
					</Button>
				{/snippet}
			</Dialog.Close>
		</div>
		<div class="grid min-h-0 flex-1 overflow-y-auto md:grid-cols-[minmax(0,1fr)_20rem]">
			<div class="flex flex-col gap-4 p-4">
				<div class="min-w-0 space-y-2">
					<div class="flex min-h-5 items-center justify-between gap-2">
						<Label for="{id}-endpoint">Endpoint</Label>
						{@render hint(
							'Endpoint',
							`Where the device reaches this server, with the port, like vpn.example.com:${context.port}.`
						)}
					</div>
					<div class="flex min-w-0 gap-2">
						<Input
							id="{id}-endpoint"
							value={endpoint}
							placeholder="Host Name or Address with Port"
							class="min-w-0 flex-1 font-mono"
							autocomplete="off"
							spellcheck={false}
							oninput={(event) => (endpoint = event.currentTarget.value)}
						/>
						{#if suggestions.length > 0}
							<DropdownMenu.Root>
								<DropdownMenu.Trigger>
									{#snippet child({ props })}
										<Button
											{...props}
											type="button"
											variant="outline"
											size="icon"
											class="size-9 shrink-0"
											aria-label="Pick an endpoint"
										>
											<span class="icon-[lucide--chevron-down] size-4" aria-hidden="true"></span>
										</Button>
									{/snippet}
								</DropdownMenu.Trigger>
								<DropdownMenu.Content align="end" class="max-h-80 max-w-96 overflow-y-auto">
									{#each suggestions as choice (choice.value)}
										<DropdownMenu.Item
											class="cursor-pointer items-start gap-2"
											onSelect={() => (endpoint = choice.value)}
										>
											<span
												class="icon-[lucide--check] mt-0.5 size-3.5 shrink-0 {endpoint.trim() ===
												choice.value
													? ''
													: 'invisible'}"
												aria-hidden="true"
											></span>
											<span class="grid min-w-0">
												<span class="truncate font-mono text-xs">{choice.value}</span>
												<span
													class="text-muted-foreground flex min-w-0 items-baseline gap-2 text-xs"
												>
													<span class="truncate">{choice.label}</span>
													{#if choice.detail}
														<span class="truncate font-mono">{choice.detail}</span>
													{/if}
												</span>
											</span>
										</DropdownMenu.Item>
									{/each}
								</DropdownMenu.Content>
							</DropdownMenu.Root>
						{/if}
					</div>
				</div>
				<div class="min-w-0 space-y-2">
					<div class="flex min-h-5 items-center justify-between gap-2">
						<Label for="{id}-dns">DNS</Label>
						{@render hint(
							'DNS',
							'Name servers the device uses while connected, separated by commas. Leave it empty to keep its own.'
						)}
					</div>
					<Input
						id="{id}-dns"
						value={dns}
						placeholder="Optional"
						class="font-mono"
						autocomplete="off"
						spellcheck={false}
						oninput={(event) => (dns = event.currentTarget.value)}
					/>
				</div>
				<div class="flex min-w-0 flex-1 flex-col gap-2">
					<div class="flex min-h-5 items-center justify-between gap-2">
						<Label for="{id}-allowed">Send Through the Tunnel</Label>
						<div class="flex gap-1">
							<Button
								type="button"
								variant={allowedIPs === tunnel ? 'secondary' : 'ghost'}
								size="sm"
								class="h-6 px-2 text-xs"
								onclick={() => (allowedIPs = tunnel)}
							>
								Tunnel Only
							</Button>
							<Button
								type="button"
								variant={allowedIPs === everything ? 'secondary' : 'ghost'}
								size="sm"
								class="h-6 px-2 text-xs"
								onclick={() => (allowedIPs = everything)}
							>
								All Traffic
							</Button>
						</div>
					</div>
					<Textarea
						id="{id}-allowed"
						value={allowedIPs}
						rows={3}
						placeholder="One Network per Line"
						class="flex-1 resize-none font-mono text-sm"
						spellcheck={false}
						oninput={(event) => (allowedIPs = event.currentTarget.value)}
					/>
				</div>
				<div class="flex min-h-9 items-center gap-2.5 rounded-md border px-3 py-2">
					<Checkbox
						id="{id}-keepalive"
						checked={keepAlive}
						onCheckedChange={(value) => (keepAlive = value === true)}
					/>
					<Label for="{id}-keepalive" class="leading-snug">Keep Alive Every 25 Seconds</Label>
				</div>
			</div>
			<div class="bg-muted/30 flex flex-col gap-3 border-t p-4 md:border-t-0 md:border-l">
				<Tabs.Root value={view} onValueChange={(value) => (view = value as 'qr' | 'text')}>
					<Tabs.List class="w-full">
						<Tabs.Trigger value="qr" class="flex-1">QR Code</Tabs.Trigger>
						<Tabs.Trigger value="text" class="flex-1">Text</Tabs.Trigger>
					</Tabs.List>
				</Tabs.Root>
				<div class="flex min-h-72 flex-1 items-center justify-center">
					<div class="grid rounded-lg bg-white p-2" class:hidden={view !== 'qr'}>
						{#key qr.version}
							<div
								class="col-start-1 row-start-1 flex"
								transition:fade={{ duration: prefersReducedMotion.current ? 0 : 200 }}
							>
								<QRCode
									id="{id}-qr-{qr.version}"
									value={qr.value}
									size={256}
									logo="/logo/black.svg"
								/>
							</div>
						{/key}
					</div>
					{#if view === 'text'}
						<pre
							class="bg-background h-72 w-full overflow-auto rounded-md border p-2 font-mono text-xs break-all whitespace-pre-wrap">{config}</pre>
					{/if}
				</div>
				<div class="grid grid-cols-2 gap-2">
					{#if view === 'qr'}
						<Button
							variant="outline"
							class="col-span-2 gap-2"
							onclick={() => canvasToPNGDownload(`${id}-qr-${qr.version}`, `${file}.png`)}
						>
							<span class="icon-[lucide--download] size-4" aria-hidden="true"></span>
							Download QR Code
						</Button>
					{:else}
						<Button variant="outline" class="gap-2" onclick={copy}>
							<span class="icon-[lucide--copy] size-4" aria-hidden="true"></span>
							Copy
						</Button>
						<Button
							variant="outline"
							class="gap-2"
							onclick={() => stringToTextDownload(config, `${file}.conf`)}
						>
							<span class="icon-[lucide--download] size-4" aria-hidden="true"></span>
							Download
						</Button>
					{/if}
				</div>
			</div>
		</div>
	</Dialog.Content>
</Dialog.Root>
