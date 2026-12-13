<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { createSwitch, updateSwitch } from '$lib/api/network/switch';
	import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import * as RadioGroup from '$lib/components/ui/radio-group/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import * as Tabs from '$lib/components/ui/tabs/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { Iface } from '$lib/types/network/iface';
	import {
		StandardSwitchRCConflictsSchema,
		type StandardSwitch,
		type SwitchList
	} from '$lib/types/network/switch';
	import { isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { onDestroy, untrack, type Snippet } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { errorCode } from '../../../Shares/shared';
	import { inUseReason, usageChips } from '../switches';
	import AddressList from './AddressList.svelte';
	import {
		addressObjects,
		draftFrom,
		fieldError,
		gatewayObjects,
		hostLayer3,
		macObjects,
		newPolicy,
		payload,
		policyProblem,
		portChoices,
		problems,
		rcConflictText,
		requestError,
		routable,
		switchConnection,
		switchObjects,
		TAB_FIELDS,
		type Context,
		type Draft,
		type Family,
		type Field,
		type Gateway,
		type Limits,
		type MACMode,
		type Mode4,
		type Mode6,
		type PolicyDraft,
		type Tab,
		type VLANMode
	} from './standard';
	import { typing } from '../../../typing.svelte';

	let {
		hostname,
		sw,
		switches,
		interfaces,
		context,
		contextReady,
		host,
		readOnly = false,
		onClose,
		onSaved
	}: {
		hostname: string;
		sw?: StandardSwitch;
		switches: SwitchList;
		interfaces: Iface[];
		context: Context;
		contextReady: boolean;
		host: string;
		readOnly?: boolean;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const TABS: { value: Tab; label: string; icon: string }[] = [
		{ value: 'general', label: 'General', icon: 'icon-[lucide--settings-2]' },
		{ value: 'ports', label: 'Ports & VLANs', icon: 'icon-[lucide--ethernet-port]' },
		{ value: 'ipv4', label: 'IPv4', icon: 'icon-[lucide--globe]' },
		{ value: 'ipv6', label: 'IPv6', icon: 'icon-[lucide--globe-2]' }
	];
	const TEXT_FIELDS: Field[] = ['name', 'mtu', 'vlanTag', 'defaultAccessVlan', 'hostVlan'];

	const id = $props.id();
	const lifetime = new AbortController();
	const saved = untrack(() => sw);
	const list = untrack(() => switches);
	const live = untrack(() => interfaces);
	const byName = new Map(live.map((iface) => [iface.name, iface]));
	const initial = draftFrom(saved);
	const usages = saved?.usedBy ?? [];
	const usageReason = inUseReason(usages);
	const guestsAttached = usages.some((usage) => usage.type === 'vm' || usage.type === 'jail');
	const others = list.standard.filter((other) => other.id !== saved?.id);
	const limits: Limits = {
		taken: [...others.map((sw) => sw.name), ...list.manual.map((sw) => sw.name)],
		routeOwner4: others.find((sw) => sw.defaultRoute)?.name ?? '',
		routeOwner6: others.find((sw) => sw.defaultRoute6)?.name ?? '',
		portMAC: (port) => {
			const iface = byName.get(port);
			return (iface?.ether || iface?.hwaddr || '').replaceAll('-', ':');
		}
	};
	const connected = saved
		? switchConnection(
				saved,
				byName,
				untrack(() => host)
			)
		: '';
	const savedObjects = saved ? switchObjects(saved) : [];

	let draft = $state<Draft>(structuredClone(initial));
	let touched = $state<Partial<Record<Field, boolean>>>({});
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let serverErrors = $state<Partial<Record<Field, { message: string; value: string }>>>({});
	let tab = $state<Tab>('general');
	let confirm = $state<{ kind: 'addresses' | 'rc' | 'hostL3'; lines: string[] } | null>(null);
	let flags = { rc: false, hostL3: false };
	let locked = $derived(saving || readOnly);
	let issues = $derived(problems(draft, Boolean(saved), limits));
	let valid = $derived(Object.values(issues).every((issue) => !issue));
	let changed = $derived(
		!saved || JSON.stringify(payload(draft)) !== JSON.stringify(payload(initial))
	);
	let known = $derived(
		new Map([...savedObjects, ...context.objects].map((object) => [object.id, object]))
	);
	let choices = $derived(
		portChoices({
			interfaces: live,
			switches: list,
			context,
			current: saved,
			selected: draft.ports,
			draftVLAN: draft.vlanMode === 'tag' ? Number(draft.vlanTag.trim()) || 0 : 0,
			host
		})
	);
	let macChoices = $derived(macObjects([...known.values()]));
	let l3 = $derived(hostLayer3(draft));

	onDestroy(() => lifetime.abort());

	function fieldValue(field: Field): string {
		const values: Record<Field, unknown> = {
			name: draft.name.trim(),
			mtu: draft.mtu.trim(),
			private: draft.private,
			mac: [draft.macMode, draft.macPort, draft.macObject],
			ports: draft.ports,
			vlanMode: draft.vlanMode,
			vlanTag: draft.vlanTag.trim(),
			defaultAccessVlan: draft.defaultAccessVlan.trim(),
			hostVlan: draft.hostVlan.trim(),
			policies: draft.policies,
			ipv4Addresses: draft.ipv4.addresses,
			ipv4Gateway: draft.ipv4.gateway,
			ipv4Route: [draft.ipv4.mode, draft.ipv4.defaultRoute],
			ipv6Addresses: draft.ipv6.addresses,
			ipv6Gateway: draft.ipv6.gateway,
			ipv6Route: [draft.ipv6.mode, draft.ipv6.defaultRoute]
		};
		return JSON.stringify(values[field]);
	}

	function problem(field: Field): string {
		const server = serverErrors[field];
		if (server && server.value === fieldValue(field)) return server.message;
		const issue = issues[field];
		if (typing(`${id}-${field}`)) return '';
		if (!issue || attempted) return issue;
		if (!touched[field]) return '';
		return TEXT_FIELDS.includes(field) && fieldValue(field) === '""' ? '' : issue;
	}

	function tabOf(field: Field): Tab {
		return (
			(Object.keys(TAB_FIELDS) as Tab[]).find((key) => TAB_FIELDS[key].includes(field)) ?? 'general'
		);
	}

	function reset() {
		draft = structuredClone(initial);
		touched = {};
		attempted = false;
		saveError = '';
		serverErrors = {};
	}

	function togglePort(name: string, on: boolean) {
		touched.ports = true;
		if (on) {
			draft.ports = [...draft.ports, name];
			if (draft.vlanMode === 'filter') {
				draft.policies[name] ??= newPolicy(draft.defaultAccessVlan);
			}
			return;
		}
		draft.ports = draft.ports.filter((port) => port !== name);
		if (draft.macPort === name) draft.macPort = '';
	}

	function setVLANMode(mode: VLANMode) {
		draft.vlanMode = mode;
		touched.vlanMode = true;
		if (mode !== 'filter') return;
		for (const port of draft.ports) draft.policies[port] ??= newPolicy(draft.defaultAccessVlan);
	}

	function setPolicy(port: string, patch: Partial<PolicyDraft>) {
		draft.policies[port] = {
			...draft.policies[port],
			...patch
		};
		touched.policies = true;
	}

	function setGateway(family: Family, gateway: Gateway) {
		if (family === 4) draft.ipv4.gateway = gateway;
		else draft.ipv6.gateway = gateway;
		touched[family === 4 ? 'ipv4Gateway' : 'ipv6Gateway'] = true;
	}

	function submit(event: SubmitEvent) {
		event.preventDefault();
		if (readOnly) return;
		attempted = true;
		if (saving || !changed) return;
		if (!valid) {
			const first = (Object.keys(issues) as Field[]).find((field) => problem(field));
			if (first) tab = tabOf(first);
			return;
		}
		flags = { rc: false, hostL3: false };
		const stripped = choices
			.filter((choice) => draft.ports.includes(choice.name) && choice.addresses.length)
			.map((choice) => `${choice.name}: ${choice.addresses.join(', ')}`);
		if (stripped.length) {
			confirm = { kind: 'addresses', lines: stripped };
			return;
		}
		void save();
	}

	function proceed() {
		if (confirm?.kind === 'rc') flags.rc = true;
		if (confirm?.kind === 'hostL3') flags.hostL3 = true;
		confirm = null;
		void save();
	}

	async function save() {
		saving = true;
		saveError = '';
		const name = draft.name.trim();
		const fallback = saved ? 'The switch couldn’t be saved.' : 'The switch couldn’t be added.';
		const request = {
			...payload(draft),
			confirmRCConflicts: flags.rc,
			confirmHostLayer3Removal: flags.hostL3
		};
		try {
			const options = { hostname, signal: lifetime.signal };
			const response = saved
				? await updateSwitch(saved.id, request, options)
				: await createSwitch({ ...request, name }, options);
			if (lifetime.signal.aborted) return;
			if (!isAPIResponse(response) || response.status === 'success') {
				toast.success(saved ? `${name} saved` : `${name} added`, { position: 'bottom-center' });
				onSaved();
				onClose();
				return;
			}
			const code = errorCode(response);
			if (code === 'standard_switch_rc_conflicts_require_confirmation') {
				const parsed = StandardSwitchRCConflictsSchema.safeParse(response.data);
				confirm = { kind: 'rc', lines: parsed.success ? parsed.data.map(rcConflictText) : [] };
				return;
			}
			if (code === 'standard_switch_host_layer3_removal_requires_confirmation') {
				confirm = { kind: 'hostL3', lines: [] };
				return;
			}
			if (code === 'standard_switch_not_found') {
				toast.error(`${name} no longer exists.`, { position: 'bottom-center' });
				onSaved();
				onClose();
				return;
			}
			const detail = fieldError(response);
			if (detail) {
				serverErrors[detail.field] = { message: detail.message, value: fieldValue(detail.field) };
				tab = tabOf(detail.field);
			} else {
				saveError = requestError(response, fallback);
			}
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			saveError = fallback;
		} finally {
			if (!lifetime.signal.aborted) saving = false;
		}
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

{#snippet lock(label: string, reason: string)}
	<Tooltip.Root delayDuration={500}>
		<Tooltip.Trigger
			type="button"
			aria-label={label}
			class="text-muted-foreground focus-visible:ring-ring inline-flex size-5 shrink-0 cursor-help items-center justify-center rounded-sm focus-visible:ring-2 focus-visible:outline-none"
		>
			<span class="icon-[lucide--lock] size-3.5" aria-hidden="true"></span>
		</Tooltip.Trigger>
		<Tooltip.Content side="top" sideOffset={6} class="z-60 max-w-64 text-left">
			{reason}
		</Tooltip.Content>
	</Tooltip.Root>
{/snippet}

{#snippet heading(field: Field, text: string, labelFor?: string)}
	{@const error = problem(field)}
	<div class="flex min-w-0 flex-wrap items-baseline gap-x-1">
		{#if labelFor}
			<Label for={labelFor}>{text}</Label>
		{:else}
			<span id="{id}-{field}-heading" class="text-sm leading-none font-medium">{text}</span>
		{/if}
		{#if error}
			<span id="{id}-{field}-error" class="text-destructive text-xs">({error})</span>
		{/if}
	</div>
{/snippet}

{#snippet header(field: Field, text: string, help: string, labelFor?: string, extra?: Snippet)}
	<div class="flex min-h-5 items-center justify-between gap-2">
		{@render heading(field, text, labelFor)}
		<div class="flex items-center gap-1">
			{@render extra?.()}
			{@render hint(text, help)}
		</div>
	</div>
{/snippet}

{#snippet textField(
	field: Field,
	text: string,
	help: string,
	value: string,
	placeholder: string,
	onInput: (value: string) => void
)}
	<div class="min-w-0 space-y-2">
		{@render header(field, text, help, `${id}-${field}`)}
		<Input
			id="{id}-{field}"
			{value}
			{placeholder}
			disabled={locked}
			inputmode="numeric"
			autocomplete="off"
			spellcheck={false}
			oninput={(event) => onInput(event.currentTarget.value)}
			onblur={() => (touched[field] = true)}
			aria-invalid={problem(field) ? true : undefined}
			aria-describedby={problem(field) ? `${id}-${field}-error` : undefined}
		/>
	</div>
{/snippet}

{#snippet checkRow(
	key: string,
	text: string,
	help: string,
	checked: boolean,
	onChange: (checked: boolean) => void
)}
	<div class="flex min-h-9 items-center justify-between gap-3 rounded-md border px-3 py-2">
		<div class="flex min-w-0 items-center gap-2.5">
			<Checkbox
				id="{id}-{key}"
				{checked}
				disabled={locked}
				onCheckedChange={(value) => onChange(value === true)}
			/>
			<Label for="{id}-{key}" class="leading-snug">{text}</Label>
		</div>
		{@render hint(text, help)}
	</div>
{/snippet}

{#snippet cards(
	name: string,
	value: string,
	options: { value: string; label: string; description: string; blocked?: string }[],
	onChange: (value: string) => void,
	columns: string
)}
	<RadioGroup.Root
		{value}
		onValueChange={onChange}
		disabled={locked}
		class="grid gap-2 {columns}"
		aria-labelledby="{id}-{name}-heading"
	>
		{#each options as option (option.value)}
			<label
				for="{id}-{name}-{option.value}"
				class="has-[[data-state=checked]]:border-primary has-[[data-state=checked]]:bg-muted/40 flex min-w-0 flex-col gap-1 rounded-lg border p-2.5 {option.blocked
					? 'cursor-not-allowed opacity-60'
					: 'cursor-pointer has-[:disabled]:cursor-not-allowed has-[:disabled]:opacity-70'}"
			>
				<span class="flex items-center justify-between gap-2">
					<span class="text-sm leading-tight font-medium">{option.label}</span>
					<RadioGroup.Item
						value={option.value}
						id="{id}-{name}-{option.value}"
						disabled={Boolean(option.blocked)}
					/>
				</span>
				<span
					class="text-muted-foreground truncate text-xs leading-snug"
					title={option.blocked || option.description}>{option.blocked || option.description}</span
				>
			</label>
		{/each}
	</RadioGroup.Root>
{/snippet}

{#snippet scroller(text: string, content: Snippet)}
	<ScrollArea
		class="h-full"
		fade
		scrollbarYClasses="hidden"
		viewportProps={{ class: 'overscroll-contain', role: 'region', 'aria-label': text, tabindex: 0 }}
	>
		<div class="space-y-5 px-4 pb-4">{@render content()}</div>
	</ScrollArea>
{/snippet}

{#snippet nameLock()}
	{#if saved && !readOnly}
		{@render lock(
			'Why the name is locked',
			'Names can’t change, because permissions are granted on them'
		)}
	{/if}
{/snippet}

{#snippet general()}
	{#if usageReason}
		<section class="min-w-0 space-y-2" aria-labelledby="{id}-usedby-heading">
			<div class="flex min-h-5 items-center justify-between gap-2">
				<span id="{id}-usedby-heading" class="text-sm leading-none font-medium">Used By</span>
				{@render hint('Used By', `${usageReason}. It can only be deleted when nothing uses it.`)}
			</div>
			<ul class="flex flex-wrap gap-1.5">
				{#each usageChips(usages) as chip (chip.key)}
					<li
						class="bg-muted inline-flex max-w-56 min-w-0 items-center gap-1.5 rounded border px-1.5 py-0.5 text-xs leading-5"
						title="{chip.kind}: {chip.label}"
					>
						<span class="{chip.icon} text-muted-foreground size-3.5 shrink-0" aria-hidden="true"
						></span>
						<span class="sr-only">{chip.kind}:</span>
						<span class="truncate font-medium">{chip.label}</span>
					</li>
				{/each}
			</ul>
		</section>
	{/if}
	<div class="grid gap-4 sm:grid-cols-2">
		<div class="min-w-0 space-y-2">
			{@render header(
				'name',
				'Name',
				'How guests, DHCP and permissions refer to the switch. Letters, numbers, - and _.',
				`${id}-name`,
				nameLock
			)}
			<Input
				id="{id}-name"
				value={draft.name}
				placeholder="LAN"
				disabled={locked || Boolean(saved)}
				maxlength={128}
				autocomplete="off"
				spellcheck={false}
				oninput={(event) => (draft.name = event.currentTarget.value)}
				onblur={() => (touched.name = true)}
				aria-invalid={problem('name') ? true : undefined}
				aria-describedby={problem('name') ? `${id}-name-error` : undefined}
			/>
		</div>
		{@render textField(
			'mtu',
			'MTU',
			'Largest packet the bridge and its ports carry. Leave empty for 1500.',
			draft.mtu,
			'1500',
			(value) => (draft.mtu = value)
		)}
	</div>
	<section class="space-y-3" aria-labelledby="{id}-mac-heading">
		{@render header(
			'mac',
			'Bridge MAC Address',
			'The MAC address the bridge uses for its host addresses. Automatic takes the first port’s, or generates one when there are no ports. Taking a port’s keeps DHCP leases stable when that port carries the uplink.'
		)}
		{@render cards(
			'mac',
			draft.macMode,
			[
				...(saved
					? []
					: [
							{
								value: 'auto',
								label: 'Automatic',
								description: 'First port’s, or a new one'
							}
						]),
				{ value: 'port', label: 'From a Port', description: 'Use one port’s MAC address' },
				{
					value: 'object',
					label: 'MAC Object',
					description: 'From a network object'
				}
			],
			(value) => {
				draft.macMode = value as MACMode;
				touched.mac = true;
			},
			saved ? 'sm:grid-cols-2' : 'sm:grid-cols-3'
		)}
		{#if draft.macMode === 'port'}
			<Select.Root
				type="single"
				value={draft.macPort}
				onValueChange={(value) => {
					draft.macPort = value;
					touched.mac = true;
				}}
				disabled={locked || !draft.ports.length}
			>
				<Select.Trigger
					class="bg-background dark:hover:bg-input/30 w-full"
					aria-label="Port to take the MAC address from"
					aria-invalid={problem('mac') ? true : undefined}
				>
					{#if draft.macPort}
						<span class="flex min-w-0 items-baseline gap-2">
							<span class="font-mono">{draft.macPort}</span>
							<span class="text-muted-foreground truncate font-mono text-xs"
								>{limits.portMAC(draft.macPort)}</span
							>
						</span>
					{:else}
						<span class="text-muted-foreground">
							{draft.ports.length ? 'Choose a Port' : 'Add Ports First'}
						</span>
					{/if}
				</Select.Trigger>
				<Select.Content>
					{#each draft.ports as port (port)}
						<Select.Item value={port} label={port}>
							<div class="grid min-w-0">
								<span class="truncate font-mono">{port}</span>
								<span class="text-muted-foreground truncate font-mono text-xs">
									{limits.portMAC(port) || 'No MAC address'}
								</span>
							</div>
						</Select.Item>
					{/each}
				</Select.Content>
			</Select.Root>
		{:else if draft.macMode === 'object'}
			<Select.Root
				type="single"
				value={draft.macObject === null ? '' : String(draft.macObject)}
				onValueChange={(value) => {
					draft.macObject = value ? Number(value) : null;
					touched.mac = true;
				}}
				disabled={locked || !macChoices.length}
			>
				<Select.Trigger
					class="bg-background dark:hover:bg-input/30 w-full"
					aria-label="MAC object"
					aria-invalid={problem('mac') ? true : undefined}
				>
					{#if draft.macObject !== null}
						{@const object = known.get(draft.macObject)}
						<span class="flex min-w-0 items-baseline gap-2">
							<span class="truncate">{object?.name ?? `Object ${draft.macObject}`}</span>
							<span class="text-muted-foreground shrink-0 font-mono text-xs"
								>{object?.entries?.[0]?.value}</span
							>
						</span>
					{:else}
						<span class="text-muted-foreground">
							{macChoices.length ? 'Choose a MAC Object' : 'No MAC Objects Yet'}
						</span>
					{/if}
				</Select.Trigger>
				<Select.Content>
					{#each macChoices as object (object.id)}
						<Select.Item value={String(object.id)} label={object.name}>
							<div class="grid min-w-0">
								<span class="truncate">{object.name}</span>
								<span class="text-muted-foreground truncate font-mono text-xs">
									{object.entries?.[0]?.value}
								</span>
							</div>
						</Select.Item>
					{/each}
				</Select.Content>
			</Select.Root>
		{/if}
	</section>
	<div class="space-y-2">
		{@render checkRow(
			'private',
			'Private',
			'Keep VMs and jails on this switch from reaching each other directly; they can still reach the ports and the host.',
			draft.private,
			(value) => {
				draft.private = value;
				touched.private = true;
			}
		)}
		{#if problem('private')}
			<p class="text-destructive text-xs">Private ({problem('private')})</p>
		{/if}
		{@render checkRow(
			'offloads',
			'Disable Port Offloads',
			'Turn off checksum and segmentation offloads on the ports, which keeps the link from flapping as VM and jail interfaces come and go.',
			draft.offloads,
			(value) => (draft.offloads = value)
		)}
	</div>
{/snippet}

{#snippet portPicker()}
	<section class="space-y-2" aria-labelledby="{id}-ports-heading">
		{@render header(
			'ports',
			'Ports',
			'Interfaces that join the switch. Their own addresses are removed when they join, and guests on the switch reach the network through them.'
		)}
		{#if !contextReady}
			<p class="text-muted-foreground text-xs">Checking which interfaces are free…</p>
		{/if}
		{#if choices.length}
			<ul class="divide-y rounded-md border" aria-labelledby="{id}-ports-heading">
				{#each choices as choice (choice.name)}
					{@const checked = draft.ports.includes(choice.name)}
					{@const blocked = !checked && Boolean(choice.blocked)}
					{@const note = blocked
						? choice.blocked
						: checked && choice.addresses.length
							? `Its addresses are removed when it joins: ${choice.addresses.join(', ')}`
							: choice.warning}
					<li>
						<label
							for="{id}-port-{choice.name}"
							class="flex min-w-0 items-center gap-3 px-3 py-2 {blocked || locked
								? 'cursor-not-allowed'
								: 'cursor-pointer'} {blocked ? 'opacity-60' : ''}"
						>
							<Checkbox
								id="{id}-port-{choice.name}"
								{checked}
								disabled={locked || blocked}
								onCheckedChange={(value) => togglePort(choice.name, value === true)}
							/>
							<span class="{choice.icon} text-muted-foreground size-4 shrink-0" aria-hidden="true"
							></span>
							<span class="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)]">
								<span class="flex min-w-0 items-baseline gap-2">
									<span class="truncate font-mono text-sm">{choice.name}</span>
									{#if choice.link}
										<span
											class="size-1.5 shrink-0 self-center rounded-full {choice.link.tone === 'good'
												? 'bg-emerald-500'
												: choice.link.tone === 'warning'
													? 'bg-amber-500'
													: 'bg-muted-foreground/50'}"
											aria-hidden="true"
										></span>
										<span class="text-muted-foreground shrink-0 text-xs">
											{choice.link.label}{choice.link.speed ? ` · ${choice.link.speed}` : ''}
										</span>
									{/if}
								</span>
								<span
									class="truncate text-xs {note && !blocked
										? 'text-amber-600 dark:text-amber-400'
										: 'text-muted-foreground'}"
								>
									{note || [choice.detail, choice.label].filter(Boolean).join(' · ')}
								</span>
							</span>
						</label>
					</li>
				{/each}
			</ul>
		{:else}
			<p class="text-muted-foreground rounded-md border px-3 py-2 text-sm">
				There are no physical, VLAN or aggregate interfaces on this node. A switch without ports
				still connects its guests to each other and to the host.
			</p>
		{/if}
	</section>
{/snippet}

{#snippet vlanFields()}
	{@const filterReason = 'Detach its VMs and jails first'}
	{@const leaveFilter = guestsAttached && initial.vlanMode === 'filter' ? filterReason : ''}
	<section class="space-y-3" aria-labelledby="{id}-vlanMode-heading">
		{@render header(
			'vlanMode',
			'VLANs',
			'Tagging puts every port on one VLAN through VLAN interfaces like em0.10. Filtering lets each port carry its own VLANs, and guests join one VLAN. Turning filtering on or off needs the switch’s VMs and jails detached first.'
		)}
		{@render cards(
			'vlanMode',
			draft.vlanMode,
			[
				{
					value: 'none',
					label: 'None',
					description: 'Ports carry untagged traffic',
					blocked: leaveFilter
				},
				{
					value: 'tag',
					label: 'Tag Ports',
					description: 'Every port joins through one VLAN',
					blocked: leaveFilter
				},
				{
					value: 'filter',
					label: 'VLAN Filtering',
					description: 'Per-port access or trunk VLANs',
					blocked: guestsAttached && initial.vlanMode !== 'filter' ? filterReason : ''
				}
			],
			(value) => setVLANMode(value as VLANMode),
			'sm:grid-cols-3'
		)}
		{#if draft.vlanMode === 'tag'}
			{@render textField(
				'vlanTag',
				'VLAN Tag',
				'Sylve creates a VLAN interface with this tag on each port, like em0.10, and adds that to the bridge.',
				draft.vlanTag,
				'10',
				(value) => (draft.vlanTag = value)
			)}
		{:else if draft.vlanMode === 'filter'}
			<div class="grid gap-4 sm:grid-cols-2">
				{@render textField(
					'defaultAccessVlan',
					'Guest VLAN',
					'The VLAN that VM and jail interfaces join. Leave empty to refuse them.',
					draft.defaultAccessVlan,
					'None',
					(value) => (draft.defaultAccessVlan = value)
				)}
				{@render textField(
					'hostVlan',
					'Host VLAN',
					'The VLAN the host’s own addresses on this switch live on. Leave empty to keep the switch layer 2 only.',
					draft.hostVlan,
					'None',
					(value) => (draft.hostVlan = value)
				)}
			</div>
			{#if draft.ports.length}
				<section class="space-y-2" aria-labelledby="{id}-policies-heading">
					{@render header(
						'policies',
						'Port Modes',
						'Access ports carry one VLAN untagged. Trunk ports carry tagged VLANs, plus an optional untagged native VLAN. List tagged VLANs with commas and ranges, like 20,30-32.'
					)}
					<ul class="space-y-2">
						{#each draft.ports as port (port)}
							{@const policy = draft.policies[port]}
							{@const invalid =
								!typing(`${id}-policies-${port}`) &&
								(attempted || touched.policies) &&
								Boolean(policyProblem(draft.policies[port]))}
							<li
								class="grid gap-2 rounded-md border p-2 sm:grid-cols-[minmax(0,7rem)_8rem_minmax(0,1fr)] sm:items-center"
							>
								<span class="truncate px-1 font-mono text-sm">{port}</span>
								<Select.Root
									type="single"
									value={policy.mode}
									onValueChange={(value) => setPolicy(port, { mode: value as PolicyDraft['mode'] })}
									disabled={locked}
								>
									<Select.Trigger
										class="bg-background dark:hover:bg-input/30 w-full"
										aria-label="Mode of {port}"
									>
										{policy.mode === 'access' ? 'Access' : 'Trunk'}
									</Select.Trigger>
									<Select.Content>
										<Select.Item value="access" label="Access" />
										<Select.Item value="trunk" label="Trunk" />
									</Select.Content>
								</Select.Root>
								{#if policy.mode === 'access'}
									<Input
										id="{id}-policies-{port}-untagged"
										value={policy.untagged}
										placeholder="VLAN"
										inputmode="numeric"
										disabled={locked}
										aria-label="Access VLAN of {port}"
										aria-invalid={invalid ? true : undefined}
										oninput={(event) => setPolicy(port, { untagged: event.currentTarget.value })}
									/>
								{:else}
									<div class="flex min-w-0 gap-2">
										<Input
											id="{id}-policies-{port}-native"
											value={policy.untagged}
											placeholder="Native"
											inputmode="numeric"
											class="w-24 shrink-0"
											disabled={locked}
											aria-label="Native VLAN of {port}"
											aria-invalid={invalid ? true : undefined}
											oninput={(event) => setPolicy(port, { untagged: event.currentTarget.value })}
										/>
										<Input
											id="{id}-policies-{port}-tagged"
											value={policy.tagged}
											placeholder="Tagged VLANs"
											class="min-w-0 flex-1 font-mono"
											disabled={locked}
											aria-label="Tagged VLANs of {port}"
											aria-invalid={invalid ? true : undefined}
											oninput={(event) => setPolicy(port, { tagged: event.currentTarget.value })}
										/>
									</div>
								{/if}
							</li>
						{/each}
					</ul>
				</section>
			{/if}
		{/if}
	</section>
{/snippet}

{#snippet ports()}
	{@render portPicker()}
	{@render vlanFields()}
{/snippet}

{#snippet gatewayField(family: Family)}
	{@const field = family === 4 ? 'ipv4Gateway' : 'ipv6Gateway'}
	{@const gateway = family === 4 ? draft.ipv4.gateway : draft.ipv6.gateway}
	{@const options = gatewayObjects([...known.values()], family)}
	<div class="min-w-0 space-y-2">
		{@render header(
			field,
			'Gateway',
			'Optional. The router the default route points at. Type an address or pick a host object.',
			'objectId' in gateway ? undefined : `${id}-${field}`
		)}
		<div class="flex min-w-0 gap-2">
			{#if 'objectId' in gateway}
				{@const object = known.get(gateway.objectId)}
				<div
					class="bg-muted/40 flex h-9 min-w-0 flex-1 items-center gap-2 rounded-md border px-3 text-sm"
				>
					<span
						class="icon-[clarity--objects-solid] text-muted-foreground size-4 shrink-0"
						aria-hidden="true"
					></span>
					<span class="flex min-w-0 items-baseline gap-2">
						<span class="max-w-full shrink-0 truncate font-medium"
							>{object?.name ?? `Object ${gateway.objectId}`}</span
						>
						<span class="text-muted-foreground truncate font-mono text-xs">
							{object?.entries?.[0]?.value}
						</span>
					</span>
				</div>
				{#if !locked}
					<Button
						type="button"
						variant="outline"
						size="icon"
						class="size-9 shrink-0"
						aria-label="Clear the gateway"
						onclick={() => setGateway(family, { ip: '' })}
					>
						<span class="icon-[lucide--x] size-4" aria-hidden="true"></span>
					</Button>
				{/if}
			{:else}
				<Input
					id="{id}-{field}"
					value={gateway.ip}
					placeholder={family === 4 ? '192.168.10.254' : 'fd00:10::fe'}
					class="min-w-0 flex-1 font-mono"
					disabled={locked}
					autocomplete="off"
					spellcheck={false}
					oninput={(event) => setGateway(family, { ip: event.currentTarget.value })}
					onblur={() => (touched[field] = true)}
					aria-invalid={problem(field) ? true : undefined}
					aria-describedby={problem(field) ? `${id}-${field}-error` : undefined}
				/>
				{#if options.length && !locked}
					<DropdownMenu.Root>
						<DropdownMenu.Trigger>
							{#snippet child({ props })}
								<Button {...props} type="button" variant="outline" class="h-9 shrink-0 gap-1.5">
									<span class="icon-[clarity--objects-solid] size-3.5" aria-hidden="true"></span>
									Use Object
								</Button>
							{/snippet}
						</DropdownMenu.Trigger>
						<DropdownMenu.Content align="end" class="max-w-80">
							{#each options as object (object.id)}
								<DropdownMenu.Item
									class="cursor-pointer"
									onSelect={() => setGateway(family, { objectId: object.id })}
								>
									<span class="grid min-w-0">
										<span class="truncate">{object.name}</span>
										<span class="text-muted-foreground truncate font-mono text-xs">
											{object.entries?.[0]?.value}
										</span>
									</span>
								</DropdownMenu.Item>
							{/each}
						</DropdownMenu.Content>
					</DropdownMenu.Root>
				{/if}
			{/if}
		</div>
	</div>
{/snippet}

{#snippet familyTab(family: Family)}
	{@const state = family === 4 ? draft.ipv4 : draft.ipv6}
	{@const prefix = family === 4 ? 'ipv4' : 'ipv6'}
	{#if !l3}
		<div class="text-muted-foreground space-y-3 rounded-md border px-4 py-3 text-sm">
			<p>
				With VLAN filtering and no host VLAN the switch is layer 2 only, so the host has no IPv{family}
				address on it.
			</p>
			<Button type="button" variant="outline" size="sm" onclick={() => (tab = 'ports')}>
				Set a Host VLAN
			</Button>
		</div>
	{:else}
		<section class="space-y-3" aria-labelledby="{id}-{prefix}Mode-heading">
			<div class="flex min-h-5 items-center justify-between gap-2">
				<span id="{id}-{prefix}Mode-heading" class="text-sm leading-none font-medium"
					>Host IPv{family}</span
				>
				{@render hint(
					`Host IPv${family}`,
					family === 4
						? 'How the host gets an IPv4 address on this switch, if at all.'
						: 'How the host uses IPv6 on this switch. Link-local only keeps IPv6 on without global addresses.'
				)}
			</div>
			{#if family === 4}
				{@render cards(
					`${prefix}Mode`,
					draft.ipv4.mode,
					[
						{ value: 'none', label: 'None', description: 'No IPv4 address' },
						{ value: 'static', label: 'Static', description: 'Addresses you set' },
						{ value: 'dhcp', label: 'DHCP', description: 'Leased from a DHCP server' }
					],
					(value) => {
						draft.ipv4.mode = value as Mode4;
						touched.ipv4Route = true;
					},
					'sm:grid-cols-3'
				)}
			{:else}
				{@render cards(
					`${prefix}Mode`,
					draft.ipv6.mode,
					[
						{ value: 'off', label: 'Off', description: 'No IPv6 at all' },
						{ value: 'linklocal', label: 'Link-Local', description: 'Only an fe80:: address' },
						{ value: 'static', label: 'Static', description: 'Addresses you set' },
						{ value: 'slaac', label: 'SLAAC', description: 'Set by the router' }
					],
					(value) => {
						draft.ipv6.mode = value as Mode6;
						touched.ipv6Route = true;
					},
					'grid-cols-2 sm:grid-cols-4'
				)}
			{/if}
		</section>
		{#if state.mode === 'static'}
			{@const field = family === 4 ? 'ipv4Addresses' : 'ipv6Addresses'}
			<div class="min-w-0 space-y-2">
				{@render header(
					field,
					'Addresses',
					'The first address is the primary one; the rest are aliases. Objects add every address they hold.',
					`${id}-${field}`
				)}
				<AddressList
					id="{id}-{field}"
					{family}
					value={state.addresses}
					objects={addressObjects([...known.values()], family)}
					{known}
					disabled={locked}
					showErrors={attempted || Boolean(touched[field])}
					onChange={(next) => {
						if (family === 4) draft.ipv4.addresses = next;
						else draft.ipv6.addresses = next;
					}}
					onBlur={() => (touched[field] = true)}
				/>
			</div>
			{@render gatewayField(family)}
		{/if}
		{#if routable(state.mode)}
			{@const field = family === 4 ? 'ipv4Route' : 'ipv6Route'}
			<div class="space-y-1">
				{@render checkRow(
					field,
					state.mode === 'dhcp'
						? 'Use the DHCP Default Route'
						: state.mode === 'slaac'
							? 'Use the Router’s Default Route'
							: `IPv${family} Default Route`,
					`Send IPv${family} traffic with no better route out through this switch. Only one switch can have the IPv${family} default route.`,
					state.defaultRoute,
					(value) => {
						state.defaultRoute = value;
						touched[field] = true;
					}
				)}
				{#if problem(field)}
					<p class="text-destructive text-xs">Default Route ({problem(field)})</p>
				{/if}
			</div>
		{/if}
	{/if}
{/snippet}

{#snippet ipv4()}
	{@render familyTab(4)}
{/snippet}

{#snippet ipv6()}
	{@render familyTab(6)}
{/snippet}

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open && !saving) onClose();
	}}
>
	<Dialog.Content
		class="flex h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 sm:h-[min(44rem,90dvh)] sm:max-w-3xl"
		showCloseButton={false}
		escapeKeydownBehavior={saving ? 'ignore' : 'close'}
		interactOutsideBehavior={saving ? 'ignore' : 'close'}
		aria-busy={saving}
	>
		<form class="flex min-h-0 flex-1 flex-col" onsubmit={submit} novalidate>
			<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
				<Dialog.Header class="min-w-0 text-left">
					<Dialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
						<span
							class="{readOnly
								? 'icon-[lucide--eye]'
								: saved
									? 'icon-[lucide--pencil]'
									: 'icon-[lucide--plus]'} text-zen-highlight-foreground size-5 shrink-0"
							aria-hidden="true"
						></span>
						<span class="min-w-0 break-all">
							{saved ? (readOnly ? saved.name : `Edit Switch — ${saved.name}`) : 'New Switch'}
						</span>
					</Dialog.Title>
					<Dialog.Description class="sr-only">
						{saved
							? `The standard switch ${saved.name} on the bridge ${saved.bridgeName}.`
							: 'Create a bridge that Sylve manages, with its ports, VLANs and host addresses.'}
					</Dialog.Description>
				</Dialog.Header>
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
			{#if connected && !readOnly}
				<p
					class="mx-4 mt-3 flex shrink-0 items-start gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-sm"
					role="note"
				>
					<span
						class="icon-[lucide--plug-zap] mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-400"
						aria-hidden="true"
					></span>
					You’re connected to Sylve through this switch ({connected}). A wrong change can cut you
					off, and there’s no automatic undo.
				</p>
			{/if}
			<Tabs.Root bind:value={tab} class="min-h-0 min-w-0 flex-1 gap-0">
				<div class="shrink-0 px-4 pt-4">
					<Tabs.List class="mb-4 w-full">
						{#each TABS as entry (entry.value)}
							{@const error = TAB_FIELDS[entry.value].some((field) => problem(field))}
							<Tabs.Trigger
								value={entry.value}
								class="gap-1 px-1 text-xs sm:gap-1.5 sm:px-2 sm:text-sm"
								aria-label={error ? `${entry.label}: has errors` : undefined}
							>
								<span class="{entry.icon} size-3.5" aria-hidden="true"></span>{entry.label}
								{#if error}
									<span class="bg-destructive size-1.5 shrink-0 rounded-full" aria-hidden="true"
									></span>
								{/if}
							</Tabs.Trigger>
						{/each}
					</Tabs.List>
				</div>
				<Tabs.Content value="general" class="mt-0 min-h-0" tabindex={-1}>
					{@render scroller('General', general)}
				</Tabs.Content>
				<Tabs.Content value="ports" class="mt-0 min-h-0" tabindex={-1}>
					{@render scroller('Ports and VLANs', ports)}
				</Tabs.Content>
				<Tabs.Content value="ipv4" class="mt-0 min-h-0" tabindex={-1}>
					{@render scroller('IPv4', ipv4)}
				</Tabs.Content>
				<Tabs.Content value="ipv6" class="mt-0 min-h-0" tabindex={-1}>
					{@render scroller('IPv6', ipv6)}
				</Tabs.Content>
			</Tabs.Root>
			{#if saveError}
				<p class="text-destructive shrink-0 border-t px-4 py-3 text-sm break-words" role="alert">
					{saveError}
				</p>
			{/if}
			<div class="flex shrink-0 items-center justify-between gap-3 border-t p-4">
				{#if readOnly}
					<p class="text-muted-foreground text-sm">You can view this switch but not change it.</p>
				{:else}
					<Button
						type="button"
						variant="outline"
						class="h-9"
						disabled={saving || !changed}
						onclick={reset}
					>
						Reset
					</Button>
					<Button
						type="submit"
						class="h-9 gap-2"
						disabled={saving || (Boolean(saved) && !changed) || (attempted && !valid)}
					>
						{#if saving}
							<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
							></span>
							Applying…
						{:else}
							{saved ? 'Save Changes' : 'Add Switch'}
						{/if}
					</Button>
				{/if}
			</div>
		</form>
	</Dialog.Content>
</Dialog.Root>

{#if confirm}
	<AlertDialog.Root
		open
		onOpenChange={(open) => {
			if (!open) confirm = null;
		}}
	>
		<AlertDialog.Content>
			<AlertDialog.Header class="text-left">
				<AlertDialog.Title>
					{confirm.kind === 'addresses'
						? 'Remove Addresses From Ports?'
						: confirm.kind === 'rc'
							? 'Ports Have Settings Elsewhere'
							: 'Remove Host Addresses?'}
				</AlertDialog.Title>
				<AlertDialog.Description class="text-pretty">
					{#if confirm.kind === 'addresses'}
						These ports have addresses, which are removed when they join the switch. Anything
						reaching the host through them loses its connection.
					{:else if confirm.kind === 'rc'}
						rc.conf or other bridges also configure these ports. Sylve doesn’t change those
						settings, so they may come back when the host starts.
					{:else}
						With VLAN filtering and no host VLAN the switch is layer 2 only. Its saved IPv4 and IPv6
						settings are deleted, and the host stops using its addresses on it.
					{/if}
				</AlertDialog.Description>
			</AlertDialog.Header>
			{#if confirm.lines.length}
				<ul class="max-h-48 space-y-1 overflow-y-auto rounded-md border px-3 py-2 text-sm">
					{#each confirm.lines as line, index (index)}
						<li class="break-words">{line}</li>
					{/each}
				</ul>
			{/if}
			<AlertDialog.Footer>
				<AlertDialog.Cancel>Cancel</AlertDialog.Cancel>
				<AlertDialog.Action onclick={proceed}>
					{confirm.kind === 'hostL3' ? 'Remove and Save' : 'Continue'}
				</AlertDialog.Action>
			</AlertDialog.Footer>
		</AlertDialog.Content>
	</AlertDialog.Root>
{/if}
