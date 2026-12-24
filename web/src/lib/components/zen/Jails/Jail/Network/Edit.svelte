<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import {
		addNetwork,
		getHostInterfaces,
		updateNetwork,
		type JailNetworkWriteRequest
	} from '$lib/api/jail/jail';
	import { Input } from '$lib/components/ui/input/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { Jail, JailHostInterfaceTarget, JailNetwork } from '$lib/types/jail/jail';
	import type { NetworkObject } from '$lib/types/network/object';
	import { asResult, isAPIResponse } from '$lib/utils/http';
	import { parseVLANPolicyDraft } from '$lib/utils/network/vlan';
	import { isValidIPv4, isValidIPv6, isValidMACAddress } from '$lib/utils/string';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { SvelteSet } from 'svelte/reactivity';
	import Picker from '../../../Datacenter/Permissions/Picker.svelte';
	import { typing } from '../../../typing.svelte';
	import FieldBlock from '../../../VMs/Create/Field.svelte';
	import Toggle from '../../../VMs/Create/Toggle.svelte';
	import EditDialog from '../../../VMs/VM/EditDialog.svelte';
	import {
		ADDRESS_MODES,
		objectOptions,
		typedAddress,
		type AddressMode,
		type SwitchChoice
	} from '../../Create/create';
	import {
		HIDDEN_HOST_INTERFACE_REASONS,
		HOST_INTERFACE_REASONS,
		hostInterface,
		networkProblem,
		type Field
	} from './network';

	type Kind = 'switch' | 'interface';
	type VLANMode = '' | 'access' | 'trunk';

	let {
		hostname,
		jail,
		network,
		switches,
		objects,
		hostAdmin,
		running = false,
		onClose,
		onSaved
	}: {
		hostname: string;
		jail: Jail;
		network: JailNetwork | null;
		switches: SwitchChoice[];
		objects: NetworkObject[];
		hostAdmin: boolean;
		running?: boolean;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const target = untrack(() => jail);
	const current = untrack(() => network);
	const others = target.networks.filter((entry) => entry.id !== current?.id);
	const routed = others.find((entry) => entry.defaultGateway) ?? null;
	const linux = target.type === 'linux';
	const keep = new Set(
		[current?.macId, current?.ipv4Id, current?.ipv6Id].filter(
			(value): value is number => typeof value === 'number' && value > 0
		)
	);
	const lifetime = new AbortController();
	const learned = current
		? [current.dhcp ? 'DHCP' : '', current.slaac ? 'SLAAC' : ''].filter(Boolean).join(' and ')
		: '';

	function modeOf(auto: boolean | null, object: number | null, linkLocal = false): AddressMode {
		if (auto) return 'auto';
		if (object) return 'static';
		return linkLocal ? 'linklocal' : 'off';
	}

	function ref(value: number | null | undefined): string {
		return value ? `obj:${value}` : '';
	}

	const start = {
		kind: (current && hostInterface(current) ? 'interface' : 'switch') as Kind,
		name: current?.name ?? '',
		switch: current
			? (current.standardSwitch?.name ?? current.manualSwitch?.name ?? '')
			: (untrack(() => switches).find((choice) => !choice.blocked)?.value ?? ''),
		iface: current?.hostInterface ?? '',
		ipv4Mode: current
			? modeOf(current.dhcp, current.ipv4Id)
			: ((linux ? 'static' : 'auto') as AddressMode),
		ipv4: current && !current.dhcp ? ref(current.ipv4Id) : '',
		ipv4Gateway: current && !current.dhcp ? ref(current.ipv4GwId) : '',
		ipv6Mode: current
			? modeOf(current.slaac, current.ipv6Id, current.ipv6LinkLocal)
			: ('off' as AddressMode),
		ipv6: current && !current.slaac ? ref(current.ipv6Id) : '',
		ipv6Gateway: current && !current.slaac ? ref(current.ipv6GwId) : '',
		mac: ref(current?.macId),
		vlanMode: (current?.vlanPolicy?.mode ?? '') as VLANMode,
		vlanUntagged:
			current?.vlanPolicy?.untaggedVlan === undefined
				? ''
				: String(current.vlanPolicy.untaggedVlan),
		vlanTagged: (current?.vlanPolicy?.taggedVlans ?? []).join(', '),
		gateway: current ? current.defaultGateway : !routed
	};

	let draft = $state({ ...start });
	let named = $state(Boolean(current));
	let interfaces = $state.raw<JailHostInterfaceTarget[] | null>(null);
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let rejected = $state<{ field: Field; message: string; value: string } | null>(null);
	let closed = false;
	const touched = new SvelteSet<Field>();

	onDestroy(() => {
		closed = true;
		lifetime.abort();
	});

	let locked = $derived(running && current !== null);
	let choice = $derived(switches.find((entry) => entry.value === draft.switch) ?? null);
	let filtering = $derived(draft.kind === 'switch' && Boolean(choice?.vlanFiltering));
	let interfaceChoices = $derived(
		(interfaces ?? [])
			.filter((entry) => !HIDDEN_HOST_INTERFACE_REASONS.includes(entry.reason ?? ''))
			.map((entry) => {
				const mine = entry.jailCtId === target.ctId && entry.interface === current?.hostInterface;
				const reason =
					entry.eligible || mine
						? ''
						: entry.reason === 'host_interface_used_by_jail'
							? `Used by ${entry.jailName || `jail ${entry.jailCtId}`}`
							: HOST_INTERFACE_REASONS[entry.reason ?? ''] || 'Can’t be used';
				return { value: entry.interface, reason };
			})
	);
	let bothAuto = $derived(draft.ipv4Mode === 'auto' && draft.ipv6Mode === 'auto');
	let gatewayBlock = $derived(
		routed ? `${routed.name} is the default route` : bothAuto ? 'Not with both DHCP and SLAAC' : ''
	);
	let snapshot = $derived(JSON.stringify(draft));
	let changed = $derived(!current || snapshot !== JSON.stringify(start));

	let issues = $derived.by(() => {
		const found: Partial<Record<Field, string>> = {};
		const name = draft.name.trim();
		if (!name) found.name = 'Required';
		else if (name.length > 128) found.name = 'Use at most 128 characters';
		else if (others.some((entry) => entry.name === name)) {
			found.name = 'Another network on this jail has it';
		}
		if (draft.kind === 'switch') {
			if (!draft.switch) found.switch = 'Required';
			else if (!choice) found.switch = 'It isn’t on this node';
			else if (choice.blocked) found.switch = choice.blocked;
			if (filtering) {
				if (!draft.vlanMode) found.vlan = 'Required on this switch';
				else if (!parseVLANPolicyDraft(draft.vlanMode, draft.vlanUntagged, draft.vlanTagged)) {
					found.vlan =
						draft.vlanMode === 'access'
							? 'Give the VLAN number (1–4094)'
							: 'List the tagged VLANs, and don’t repeat the untagged one';
				}
			}
			if (draft.mac && !draft.mac.startsWith('obj:') && !isValidMACAddress(draft.mac)) {
				found.mac = 'Use a MAC address';
			}
		} else if (!draft.iface) {
			found.interface = 'Required';
		}
		for (const family of [4, 6] as const) {
			const mode = family === 4 ? draft.ipv4Mode : draft.ipv6Mode;
			const field: Field = family === 4 ? 'ipv4' : 'ipv6';
			if (mode === 'auto' && linux) found[field] = 'Linux jails can’t use it';
			if (mode !== 'static') continue;
			const address = (family === 4 ? draft.ipv4 : draft.ipv6).trim();
			const gateway = (family === 4 ? draft.ipv4Gateway : draft.ipv6Gateway).trim();
			const valid = (value: string, cidr: boolean) =>
				value.startsWith('obj:') ||
				(family === 4 ? isValidIPv4(value, cidr) : isValidIPv6(value, cidr));
			if (!address) found[field] = 'Required';
			else if (!valid(address, true)) {
				found[field] = `Use an IPv${family} address with a prefix length`;
			}
			if (gateway && !valid(gateway, false)) {
				found[family === 4 ? 'ipv4Gateway' : 'ipv6Gateway'] = `Use an IPv${family} address`;
			}
		}
		if (draft.gateway && !gatewayBlock) {
			const hasGateway =
				draft.ipv4Mode === 'auto' ||
				draft.ipv6Mode === 'auto' ||
				(draft.ipv4Mode === 'static' && draft.ipv4Gateway.trim()) ||
				(draft.ipv6Mode === 'static' && draft.ipv6Gateway.trim());
			if (!hasGateway) found.gateway = 'Set a gateway, or use DHCP or SLAAC';
		}
		return found;
	});

	function valueOf(field: Field): string {
		switch (field) {
			case 'name':
				return draft.name;
			case 'switch':
				return draft.switch;
			case 'interface':
				return draft.iface;
			case 'ipv4':
				return draft.ipv4;
			case 'ipv4Gateway':
				return draft.ipv4Gateway;
			case 'ipv6':
				return draft.ipv6;
			case 'ipv6Gateway':
				return draft.ipv6Gateway;
			case 'mac':
				return draft.mac;
			case 'vlan':
				return `${draft.vlanMode}|${draft.vlanUntagged}|${draft.vlanTagged}`;
			default:
				return String(draft.gateway);
		}
	}

	function problem(field: Field): string {
		if (rejected?.field === field && rejected.value === valueOf(field)) return rejected.message;
		const issue = issues[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return touched.has(field) && issue !== 'Required' ? issue : '';
	}

	function described(field: Field): string | undefined {
		return problem(field) ? `${id}-${field}-error` : undefined;
	}

	function suggest(base: string) {
		if (named || !base) return;
		const taken = new Set(others.map((entry) => entry.name));
		let name = base;
		for (let index = 2; taken.has(name); index++) name = `${base} ${index}`;
		draft.name = name;
	}

	async function loadInterfaces() {
		if (interfaces !== null || !hostAdmin) return;
		const result = await asResult(
			getHostInterfaces(target.ctId, { hostname, signal: lifetime.signal })
		);
		if (closed) return;
		interfaces = Array.isArray(result) ? result : [];
	}

	if (start.kind === 'interface') void loadInterfaces();
	if (!current) suggest(start.switch);

	function setKind(kind: string) {
		draft.kind = kind as Kind;
		if (kind === 'interface') void loadInterfaces();
		suggest(kind === 'interface' ? draft.iface : draft.switch);
	}

	function setMode(family: 4 | 6, value: string) {
		if (family === 4) draft.ipv4Mode = value as AddressMode;
		else draft.ipv6Mode = value as AddressMode;
		if (draft.ipv4Mode === 'auto' && draft.ipv6Mode === 'auto') draft.gateway = false;
	}

	function objectId(value: string): number {
		return value.startsWith('obj:') ? Number(value.slice(4)) : 0;
	}

	function rawValue(value: string): string {
		return value && !value.startsWith('obj:') ? value.trim() : '';
	}

	function request(): JailNetworkWriteRequest {
		const v4 = draft.ipv4Mode === 'static';
		const v6 = draft.ipv6Mode === 'static';
		const payload: JailNetworkWriteRequest = {
			name: draft.name.trim(),
			ip4: v4 ? objectId(draft.ipv4) : 0,
			ip4Raw: v4 ? rawValue(draft.ipv4) : '',
			ip4gw: v4 ? objectId(draft.ipv4Gateway) : 0,
			ip4gwRaw: v4 ? rawValue(draft.ipv4Gateway) : '',
			ip6: v6 ? objectId(draft.ipv6) : 0,
			ip6Raw: v6 ? rawValue(draft.ipv6) : '',
			ip6gw: v6 ? objectId(draft.ipv6Gateway) : 0,
			ip6gwRaw: v6 ? rawValue(draft.ipv6Gateway) : '',
			dhcp: draft.ipv4Mode === 'auto',
			slaac: draft.ipv6Mode === 'auto',
			ipv6LinkLocal: draft.ipv6Mode === 'linklocal',
			defaultGateway: draft.gateway && !gatewayBlock
		};
		if (draft.kind === 'interface') {
			if (!current || draft.iface !== current.hostInterface) payload.hostInterface = draft.iface;
			return payload;
		}
		payload.switchName = draft.switch;
		payload.macId = objectId(draft.mac);
		payload.macRaw = rawValue(draft.mac);
		if (filtering) {
			payload.vlanPolicy =
				parseVLANPolicyDraft(draft.vlanMode, draft.vlanUntagged, draft.vlanTagged) ?? undefined;
		}
		return payload;
	}

	async function submit() {
		attempted = true;
		if (saving || !changed || Object.keys(issues).length > 0) return;
		saving = true;
		saveError = '';
		const fallback = current
			? 'The network couldn’t be changed.'
			: 'The network couldn’t be added.';
		try {
			const payload = request();
			const result = current
				? await updateNetwork(target.ctId, current.id, payload, { hostname })
				: await addNetwork(target.ctId, payload, { hostname });
			if (closed) return;
			if (isAPIResponse(result)) {
				const found = networkProblem(result, fallback);
				if (found.field) {
					rejected = { field: found.field, message: found.message, value: valueOf(found.field) };
				} else {
					saveError = found.message;
				}
				return;
			}
			toast.success(current ? `${payload.name} saved` : `${payload.name} added to ${target.name}`, {
				position: 'bottom-center'
			});
			onSaved();
			onClose();
		} catch {
			if (!closed) saveError = fallback;
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

{#snippet segmented(
	label: string,
	options: { value: string; label: string; blocked?: string }[],
	value: string,
	onChange: (value: string) => void,
	disabled: boolean = false
)}
	<div
		class="bg-muted inline-flex h-9 shrink-0 items-center rounded-md p-0.5"
		role="radiogroup"
		aria-label={label}
	>
		{#each options as option (option.value)}
			{#if option.blocked}
				<Tooltip.Root delayDuration={300}>
					<Tooltip.Trigger>
						{#snippet child({ props })}
							<button
								{...props}
								type="button"
								role="radio"
								aria-checked="false"
								aria-disabled="true"
								class="text-muted-foreground h-8 cursor-help rounded px-3 text-sm opacity-50"
							>
								{option.label}
								<span class="sr-only">: {option.blocked}</span>
							</button>
						{/snippet}
					</Tooltip.Trigger>
					<Tooltip.Content side="top" class="z-60 max-w-64 text-left text-pretty">
						{option.blocked}
					</Tooltip.Content>
				</Tooltip.Root>
			{:else}
				<button
					type="button"
					role="radio"
					aria-checked={value === option.value}
					class="h-8 rounded px-3 text-sm transition-colors disabled:cursor-not-allowed disabled:opacity-60 {value ===
					option.value
						? 'bg-background font-medium shadow-sm'
						: 'text-muted-foreground hover:text-foreground'}"
					disabled={saving || disabled}
					onclick={() => onChange(option.value)}
				>
					{option.label}
				</button>
			{/if}
		{/each}
	</div>
{/snippet}

{#snippet address(family: 4 | 6)}
	{@const mode = family === 4 ? draft.ipv4Mode : draft.ipv6Mode}
	{@const field = family === 4 ? ('ipv4' as const) : ('ipv6' as const)}
	{@const gateway = family === 4 ? ('ipv4Gateway' as const) : ('ipv6Gateway' as const)}
	<div class="space-y-3 rounded-md border p-3">
		<div class="flex flex-wrap items-center justify-between gap-2">
			{#if problem(field) && mode !== 'static'}
				<span id="{id}-{field}-error" class="text-destructive text-sm font-medium" role="alert"
					>IPv{family} ({problem(field)})</span
				>
			{:else}
				<span class="text-sm font-medium">IPv{family}</span>
			{/if}
			{@render segmented(
				`IPv${family}`,
				ADDRESS_MODES[family].filter((option) => !linux || option.linux),
				mode,
				(value) => setMode(family, value),
				locked
			)}
		</div>
		{#if mode === 'static'}
			<div class="grid gap-3 sm:grid-cols-2">
				<FieldBlock
					id="{id}-{field}"
					label="Address"
					help="Pick a network object, or type an address with its prefix length. A typed address becomes a new object."
					error={problem(field)}
				>
					<Picker
						id="{id}-{field}"
						value={family === 4 ? draft.ipv4 : draft.ipv6}
						options={objectOptions(objects, field, keep)}
						placeholder="Choose or Type an Address"
						search="Search or type an address…"
						empty="No unused networks. Type an address."
						custom={typedAddress(family, true)}
						disabled={saving || locked}
						invalid={Boolean(problem(field))}
						describedBy={described(field)}
						onChange={(value) => {
							if (family === 4) draft.ipv4 = value;
							else draft.ipv6 = value;
							touched.add(field);
						}}
					/>
				</FieldBlock>
				<FieldBlock
					id="{id}-{gateway}"
					label="Gateway"
					help="Optional. Pick a host object or type an address."
					error={problem(gateway)}
				>
					<Picker
						id="{id}-{gateway}"
						value={family === 4 ? draft.ipv4Gateway : draft.ipv6Gateway}
						options={objectOptions(objects, gateway, keep)}
						placeholder="Optional"
						search="Search or type an address…"
						empty="No hosts. Type an address."
						custom={typedAddress(family, false)}
						disabled={saving || locked}
						invalid={Boolean(problem(gateway))}
						describedBy={described(gateway)}
						onChange={(value) => {
							if (family === 4) draft.ipv4Gateway = value;
							else draft.ipv6Gateway = value;
							touched.add(gateway);
						}}
					/>
				</FieldBlock>
			</div>
		{/if}
	</div>
{/snippet}

<EditDialog
	title={current ? `Edit Network — ${current.name}` : `Add Network — ${target.name}`}
	icon="icon-[lucide--network]"
	description={current
		? 'Where this network connects and the addresses it uses.'
		: 'Connect the jail to a switch or give it a host interface.'}
	size="sm:max-w-xl"
	{saving}
	{changed}
	error={saveError}
	action={current ? 'Save Changes' : 'Add Network'}
	busy={current ? 'Saving…' : 'Adding…'}
	onSubmit={() => void submit()}
	{onClose}
>
	{#if locked}
		<div
			class="bg-muted/40 flex items-start gap-3 rounded-md border px-3 py-2.5 text-sm"
			role="note"
		>
			<span
				class="icon-[lucide--info] text-muted-foreground mt-0.5 size-4 shrink-0"
				aria-hidden="true"
			></span>
			<div class="min-w-0 flex-1 space-y-1 leading-relaxed">
				<p>
					The jail is running, so only the switch{filtering ? ' and its VLANs' : ''} can change.
				</p>
				{#if learned}
					<p class="text-muted-foreground">
						Its {learned} addresses stay until they expire or the jail restarts.
					</p>
				{/if}
			</div>
		</div>
	{/if}

	<FieldBlock
		id="{id}-name"
		label="Name"
		help="A label for this network in Sylve. Up to 128 characters."
		error={problem('name')}
	>
		<Input
			id="{id}-name"
			value={draft.name}
			placeholder="Name"
			autocomplete="off"
			spellcheck={false}
			disabled={saving || locked}
			oninput={(event) => {
				draft.name = event.currentTarget.value;
				named = true;
			}}
			onblur={() => touched.add('name')}
			aria-invalid={problem('name') ? true : undefined}
			aria-describedby={described('name')}
		/>
	</FieldBlock>

	{#if !current}
		<FieldBlock
			id="{id}-attach"
			label="Connect To"
			help="A switch gives the jail a virtual interface on that switch. A host interface hands a physical port to the jail for as long as it runs."
			labelFor={false}
		>
			{@render segmented(
				'Connect to',
				[
					{ value: 'switch', label: 'Switch' },
					{
						value: 'interface',
						label: 'Host Interface',
						blocked: hostAdmin ? '' : 'Only host administrators can give a jail a host interface'
					}
				],
				draft.kind,
				setKind
			)}
		</FieldBlock>
	{/if}

	{#if draft.kind === 'switch'}
		<FieldBlock id="{id}-switch" label="Switch" error={problem('switch')}>
			<Select.Root
				type="single"
				value={draft.switch}
				onValueChange={(value) => {
					draft.switch = value;
					touched.add('switch');
					suggest(value);
				}}
				disabled={saving}
			>
				<Select.Trigger
					id="{id}-switch"
					class="bg-background h-9 w-full dark:hover:bg-input/30"
					aria-invalid={problem('switch') ? true : undefined}
					aria-describedby={described('switch')}
				>
					<span class="truncate {draft.switch ? '' : 'text-muted-foreground'}">
						{draft.switch || 'Switch'}
					</span>
				</Select.Trigger>
				<Select.Content class="z-60">
					{#each switches as entry (entry.value)}
						<Select.Item value={entry.value} label={entry.label} disabled={Boolean(entry.blocked)}>
							{entry.label}
							<span class="text-muted-foreground ml-auto text-xs"
								>{entry.blocked || entry.detail}</span
							>
						</Select.Item>
					{:else}
						<div class="text-muted-foreground px-2 py-1.5 text-sm">No switches on this node</div>
					{/each}
				</Select.Content>
			</Select.Root>
		</FieldBlock>
	{:else}
		<FieldBlock
			id="{id}-interface"
			label="Interface"
			help={current
				? 'The physical port the jail uses.'
				: 'A physical port the host isn’t using. The jail gets it whenever it runs.'}
			error={problem('interface')}
		>
			<Select.Root
				type="single"
				value={draft.iface}
				onValueChange={(value) => {
					draft.iface = value;
					touched.add('interface');
					suggest(value);
				}}
				disabled={saving || interfaces === null || locked}
			>
				<Select.Trigger
					id="{id}-interface"
					class="bg-background h-9 w-full dark:hover:bg-input/30"
					aria-invalid={problem('interface') ? true : undefined}
					aria-describedby={described('interface')}
				>
					<span class="truncate font-mono {draft.iface ? '' : 'text-muted-foreground font-sans'}">
						{draft.iface || (interfaces === null ? 'Loading…' : 'Interface')}
					</span>
				</Select.Trigger>
				<Select.Content class="z-60">
					{#each interfaceChoices as entry (entry.value)}
						<Select.Item value={entry.value} label={entry.value} disabled={Boolean(entry.reason)}>
							<span class="font-mono">{entry.value}</span>
							{#if entry.reason}
								<span class="text-muted-foreground ml-auto text-xs">{entry.reason}</span>
							{/if}
						</Select.Item>
					{:else}
						<div class="text-muted-foreground px-2 py-1.5 text-sm">No interfaces found</div>
					{/each}
				</Select.Content>
			</Select.Root>
		</FieldBlock>
	{/if}

	{@render address(4)}
	{@render address(6)}

	{#if draft.kind === 'switch'}
		<FieldBlock
			id="{id}-mac"
			label="MAC Address"
			help={current
				? 'Keep it, pick another unused MAC object, or type one. A typed MAC becomes a new object.'
				: 'Leave it to Sylve, pick an unused MAC object, or type one. A typed MAC becomes a new object.'}
			error={problem('mac')}
		>
			<Picker
				id="{id}-mac"
				value={draft.mac}
				options={[
					{ value: '', label: current ? 'Generate a New One' : 'Generate Automatically' },
					...objectOptions(objects, 'mac', keep)
				]}
				placeholder={current ? 'Generate a New One' : 'Generate Automatically'}
				search="Search or type a MAC…"
				empty="No unused MAC objects. Type a MAC."
				custom={(typed) => (isValidMACAddress(typed) ? typed : '')}
				disabled={saving || locked}
				invalid={Boolean(problem('mac'))}
				describedBy={described('mac')}
				onChange={(value) => {
					draft.mac = value;
					touched.add('mac');
				}}
			/>
		</FieldBlock>
		{#if filtering}
			<FieldBlock
				id="{id}-vlan"
				label="VLANs"
				help="This switch filters VLANs. Access puts the jail on one VLAN. Trunk passes the tagged VLANs you list, plus an optional untagged one."
				error={problem('vlan')}
				labelFor={false}
			>
				<div class="grid gap-3 sm:grid-cols-[auto_minmax(0,1fr)_minmax(0,1fr)] sm:items-center">
					{@render segmented(
						'VLAN mode',
						[
							{ value: 'access', label: 'Access' },
							{ value: 'trunk', label: 'Trunk' }
						],
						draft.vlanMode,
						(value) => (draft.vlanMode = value as VLANMode)
					)}
					<Input
						class={draft.vlanMode === 'trunk' ? '' : 'sm:col-span-2'}
						value={draft.vlanUntagged}
						placeholder={draft.vlanMode === 'trunk' ? 'Untagged VLAN (Optional)' : 'VLAN'}
						disabled={saving || !draft.vlanMode}
						aria-label="Untagged VLAN"
						oninput={(event) => (draft.vlanUntagged = event.currentTarget.value)}
						onblur={() => touched.add('vlan')}
					/>
					{#if draft.vlanMode === 'trunk'}
						<Input
							value={draft.vlanTagged}
							placeholder="Tagged VLANs"
							disabled={saving}
							aria-label="Tagged VLANs"
							oninput={(event) => (draft.vlanTagged = event.currentTarget.value)}
							onblur={() => touched.add('vlan')}
						/>
					{/if}
				</div>
			</FieldBlock>
		{/if}
	{/if}

	<div class="space-y-1.5">
		<Toggle
			id="{id}-gateway"
			label="Default Route"
			help="The jail sends traffic for other networks through this one. Only one network can be the default route."
			checked={draft.gateway && !gatewayBlock}
			disabled={saving}
			blocked={gatewayBlock || (locked ? 'Stop the jail to change it' : '')}
			onChange={(value) => (draft.gateway = value)}
		/>
		{#if problem('gateway')}
			<p id="{id}-gateway-error" class="text-destructive text-sm" role="alert">
				Default Route ({problem('gateway')})
			</p>
		{/if}
	</div>
</EditDialog>
