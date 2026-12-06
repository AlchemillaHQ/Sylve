<script lang="ts">
	import { wireGuardServerPeers } from '$lib/api/network/wireguard';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import Button from '$lib/components/ui/button/button.svelte';
	import CustomCheckbox from '$lib/components/ui/custom-input/checkbox.svelte';
	import CustomValueInput from '$lib/components/ui/custom-input/value.svelte';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import * as Tabs from '$lib/components/ui/tabs/index.js';
	import SpanWithIcon from '$lib/components/custom/SpanWithIcon.svelte';
	import type { WireGuardServer, WireGuardServerPeer } from '$lib/types/network/wireguard';
	import { handleAPIError } from '$lib/utils/http';
	import { sleep } from '$lib/utils';
	import {
		clientAddressesPlaceHolder,
		generateKeypair,
		generateNextClientIPs,
		generatePresharedKey,
		isValidWireGuardKey,
		wireGuardErrorText
	} from '$lib/utils/network/wireguard';
	import { toast } from 'svelte-sonner';
	import { watch } from 'runed';

	interface Props {
		server: WireGuardServer;
		open: boolean;
		id: number | null;
		afterChange: () => void;
	}

	let { server, open = $bindable(), id = null, afterChange }: Props = $props();

	let saving = $state(false);

	let peer = $derived.by((): WireGuardServerPeer | null => {
		if (id !== null) return server.peers.find((p) => p.id === id) ?? null;
		return null;
	});

	let form = $state({
		name: '',
		enabled: true,
		persistentKeepalive: false,
		privateKey: '',
		publicKey: '',
		preSharedKey: '',
		clientIPs: '',
		routableIPs: '',
		routeIPs: true
	});

	watch(
		() => open,
		(isOpen) => {
			if (isOpen) {
				form = {
					name: peer?.name ?? '',
					enabled: peer?.enabled ?? true,
					persistentKeepalive: peer?.persistentKeepalive ?? false,
					privateKey: peer?.privateKey ?? '',
					publicKey: peer?.publicKey ?? '',
					preSharedKey: peer?.preSharedKey ?? '',
					clientIPs: (peer?.clientIPs ?? []).join('\n'),
					routableIPs: (peer?.routableIPs ?? []).join('\n'),
					routeIPs: peer?.routeIPs ?? true
				};
			}
		}
	);

	function reset() {
		form = {
			name: peer?.name ?? '',
			enabled: peer?.enabled ?? true,
			persistentKeepalive: peer?.persistentKeepalive ?? false,
			privateKey: peer?.privateKey ?? '',
			publicKey: peer?.publicKey ?? '',
			preSharedKey: peer?.preSharedKey ?? '',
			clientIPs: (peer?.clientIPs ?? []).join('\n'),
			routableIPs: (peer?.routableIPs ?? []).join('\n'),
			routeIPs: peer?.routeIPs ?? true
		};
	}

	function close() {
		open = false;
	}

	function splitLines(value: string): string[] {
		return value
			.split('\n')
			.map((s) => s.trim())
			.filter((s) => s.length > 0);
	}

	async function save() {
		if (!form.name.trim()) {
			toast.error('Peer name is required', { position: 'bottom-center' });
			return;
		}

		const clientIPs = splitLines(form.clientIPs);
		if (clientIPs.length === 0) {
			toast.error('At least one client IP is required', { position: 'bottom-center' });
			return;
		}

		const trimmedKey = form.privateKey.trim();
		if (trimmedKey && !isValidWireGuardKey(trimmedKey)) {
			toast.error('Invalid private key - must be a valid 32-byte base64-encoded WireGuard key', {
				position: 'bottom-center'
			});
			return;
		}
		const trimmedPreSharedKey = form.preSharedKey.trim();
		if (trimmedPreSharedKey && !isValidWireGuardKey(trimmedPreSharedKey)) {
			toast.error('Invalid pre-shared key - must be a valid 32-byte base64-encoded WireGuard key', {
				position: 'bottom-center'
			});
			return;
		}

		const payload = {
			name: form.name.trim(),
			enabled: form.enabled,
			persistentKeepalive: form.persistentKeepalive,
			privateKey: trimmedKey || undefined,
			preSharedKey: trimmedPreSharedKey,
			clientIPs,
			routableIPs: splitLines(form.routableIPs),
			routeIPs: form.routeIPs
		};

		saving = true;
		try {
			const [response] = await Promise.all([
				id !== null ? wireGuardServerPeers.edit(id, payload) : wireGuardServerPeers.add(payload),
				sleep(800)
			]);

			if (response.status === 'success') {
				toast.success(id !== null ? 'Peer updated' : 'Peer added', {
					position: 'bottom-center'
				});
				close();
				afterChange();
				return;
			}

			handleAPIError(response);
			toast.error(wireGuardErrorText(response, 'Failed to save peer'), {
				position: 'bottom-center'
			});
		} finally {
			saving = false;
		}
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content
		class="gap-0 border-border/50 bg-card sm:max-w-137.5"
		showCloseButton={true}
		showResetButton={id !== null}
		onClose={close}
		onReset={reset}
	>
		<Dialog.Header>
			<Dialog.Title>
				{#if id !== null}
					<SpanWithIcon
						icon="icon-[mdi--account-edit-outline]"
						size="h-5 w-5"
						gap="gap-2"
						title="Edit Peer - {peer?.name ?? ''}"
					/>
				{:else}
					<SpanWithIcon
						icon="icon-[mdi--account-plus-outline]"
						size="h-5 w-5"
						gap="gap-2"
						title="Add New Peer"
					/>
				{/if}
			</Dialog.Title>
			<Dialog.Description class="text-xs text-muted-foreground">
				Configure identity and routing for a WireGuard peer connection.
			</Dialog.Description>
		</Dialog.Header>

		<Tabs.Root value="basic" class="mt-4 flex h-88 flex-col">
			<Tabs.List class="mb-1 w-full justify-start bg-accent/50">
				<Tabs.Trigger value="basic" class="flex-1 gap-2">
					<span class="icon icon-[ic--outline-shield] size-3.5"></span>
					Basic
				</Tabs.Trigger>
				<Tabs.Trigger value="keys" class="flex-1 gap-2">
					<span class="icon icon-[mynaui--key] size-3.5"></span>
					Keys
				</Tabs.Trigger>
				<Tabs.Trigger value="routing" class="flex-1 gap-2">
					<span class="icon icon-[ph--network-light] size-3.5"></span>
					Routing
				</Tabs.Trigger>
			</Tabs.List>

			<Tabs.Content value="basic" class="flex-1 overflow-y-auto space-y-4">
				<CustomValueInput
					label="Peer Name"
					placeholder="Randy's Phone"
					bind:value={form.name}
					classes="flex-1 space-y-1"
				/>
				<div class="flex items-center space-x-3 rounded-lg border border-border bg-muted/40 p-4">
					<Checkbox bind:checked={form.enabled} class="border-muted-foreground/40 bg-background" />
					<div class="grid gap-1.5 leading-none">
						<span class="text-sm font-medium leading-none">Enabled</span>
						<p class="text-[10px] italic text-muted-foreground">
							Disabled peers cannot connect to the server.
						</p>
					</div>
				</div>
				<div class="flex items-center space-x-3 rounded-lg border border-border bg-muted/40 p-4">
					<Checkbox
						bind:checked={form.persistentKeepalive}
						class="border-muted-foreground/40 bg-background"
					/>
					<div class="grid gap-1.5 leading-none">
						<span class="text-sm font-medium leading-none">Persistent Keepalive</span>
						<p class="text-[10px] italic text-muted-foreground">
							Recommended for peers behind NAT to maintain a stable connection.
						</p>
					</div>
				</div>
			</Tabs.Content>

			<Tabs.Content value="keys" class="flex-1 overflow-y-auto space-y-4">
				<CustomValueInput
					label="Private Key"
					bind:value={form.privateKey}
					type="password"
					revealOnFocus
					placeholder="Leave empty to auto generate"
				/>
				<CustomValueInput
					label="Public Key"
					value={form.publicKey}
					placeholder="Computed from private key"
					disabled
				/>
				<CustomValueInput
					label="Pre-shared Key"
					bind:value={form.preSharedKey}
					type="password"
					revealOnFocus
					placeholder="Optional"
				/>
				<Button
					variant="outline"
					class="w-full gap-2 border-primary/30 bg-transparent hover:bg-primary/10"
					onclick={async () => {
						const keypair = await generateKeypair();
						form.privateKey = keypair.privateKey;
						form.publicKey = keypair.publicKey;
						form.preSharedKey = generatePresharedKey();
					}}
				>
					<span class="icon icon-[oui--generate] size-4 text-muted-foreground"></span>
					Auto Generate All Keys
				</Button>
			</Tabs.Content>

			<Tabs.Content value="routing" class="flex-1 overflow-y-auto space-y-4">
				<CustomValueInput
					label="Client IPs"
					placeholder={clientAddressesPlaceHolder}
					bind:value={form.clientIPs}
					type="textarea"
					classes="flex-1 space-y-1"
					textAreaClasses="min-h-18 max-h-18"
					topRightButton={{
						icon: 'icon-[ix--ai]',
						tooltip: 'Auto-generate next available IPs from server subnet',
						function: async () => generateNextClientIPs(server).join('\n')
					}}
				/>
				<CustomValueInput
					label="Routable IPs"
					placeholder="192.168.1.0/24"
					bind:value={form.routableIPs}
					type="textarea"
					classes="flex-1 space-y-1"
					textAreaClasses="min-h-18 max-h-18"
					hint="Optional, one CIDR per line"
				/>
				<CustomCheckbox label="Route above IPs" bind:checked={form.routeIPs} />
			</Tabs.Content>
		</Tabs.Root>

		<Dialog.Footer>
			<div class="flex w-full justify-end pt-2">
				<Button size="sm" class="h-8" onclick={save} disabled={saving}>
					{#if saving}
						<span class="icon-[mdi--loading] mr-1 h-4 w-4 animate-spin"></span>
						{id !== null ? 'Saving Changes...' : 'Creating Peer...'}
					{:else}
						{id !== null ? 'Save Changes' : 'Create Peer'}
					{/if}
				</Button>
			</div>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
