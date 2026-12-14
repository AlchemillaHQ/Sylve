<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { getInterfaces } from '$lib/api/network/iface';
	import { getSwitches } from '$lib/api/network/switch';
	import { createDynamicDNSEntry, updateDynamicDNSEntry } from '$lib/api/services/dynamic-dns';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import type { Iface } from '$lib/types/network/iface';
	import { isSwitchList } from '$lib/types/network/switch';
	import type { DynamicDNSEntry } from '$lib/types/services/dynamic-dns';
	import { isAPIResponse } from '$lib/utils/http';
	import { buildHostInterfaceOptions, type HostInterfaceOption } from '$lib/utils/network/helpers';
	import { onDestroy, onMount, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import Segmented from '../../Containers/Spec/Segmented.svelte';
	import { typing } from '../../typing.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import Toggle from '../../VMs/Create/Toggle.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import ProviderIcon from './ProviderIcon.svelte';
	import {
		formOf,
		inputOf,
		problems,
		providerLabel,
		providerOf,
		PROVIDERS,
		RECORDS,
		serverProblem,
		SOURCES,
		type Field,
		type Form,
		type Provider,
		type RecordType,
		type SourceType
	} from './ddns';

	let {
		hostname,
		entries,
		entry = null,
		onClose,
		onSaved
	}: {
		hostname: string;
		entries: DynamicDNSEntry[];
		entry?: DynamicDNSEntry | null;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const host = untrack(() => hostname);
	const editing = untrack(() => entry);
	const lifetime = new AbortController();

	let form = $state<Form>(formOf(editing));
	let interfaces = $state.raw<HostInterfaceOption[] | null>(null);
	const touched = new SvelteSet<Field>();
	let revealed = $state(false);
	let attempted = $state(false);
	let saving = $state(false);
	let error = $state('');
	let detail = $state('');
	let serverErrors = $state<Partial<Record<Field, { message: string; value: string }>>>({});

	let issues = $derived(problems(form, entries, editing));
	let valid = $derived(Object.keys(issues).length === 0);
	let provider = $derived(providerOf(form.provider));
	let keeps = $derived(Boolean(editing && editing.provider === form.provider));

	onMount(async () => {
		const signal = lifetime.signal;
		const [list, switches] = await Promise.all([
			getInterfaces({ hostname: host, signal }).catch(() => null),
			getSwitches(host, signal).catch(() => null)
		]);
		if (signal.aborted) return;
		interfaces = buildHostInterfaceOptions({
			interfaces: (Array.isArray(list) ? list : []).sort((a, b) => a.name.localeCompare(b.name)),
			switches: isSwitchList(switches) ? switches : undefined,
			includeInterface: (iface: Iface) =>
				!/^lo\d+$/.test(iface.name) &&
				!iface.name.startsWith('epair') &&
				!iface.groups?.includes('epair'),
			getInterfaceLabel: (iface: Iface) => {
				if (iface.name === 'wgs0') return `WireGuard Server (${iface.name})`;
				const description = iface.description.trim();
				return description ? `${description} (${iface.name})` : iface.name;
			}
		});
	});

	onDestroy(() => lifetime.abort());

	function problem(field: Field): string {
		const server = serverErrors[field];
		if (server && server.value === JSON.stringify(form)) return server.message;
		const issue = issues[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return touched.has(field) && issue !== 'Required' ? issue : '';
	}

	function chooseProvider(value: Provider) {
		form.provider = value;
		if (value === 'namecheap') form.recordType = 'A';
	}

	async function save() {
		attempted = true;
		if (saving || !valid) return;
		const input = inputOf(form, editing);
		const snapshot = JSON.stringify(form);
		saving = true;
		error = '';
		detail = '';
		try {
			const result = editing
				? await updateDynamicDNSEntry(editing.id, input, host)
				: await createDynamicDNSEntry(input, host);
			if (lifetime.signal.aborted) return;
			if (isAPIResponse(result)) {
				const found = serverProblem(result, form);
				if (found.field) {
					serverErrors[found.field] = { message: found.message, value: snapshot };
				} else {
					error = found.message;
					detail = found.detail;
				}
				return;
			}
			toast.success(`${editing ? 'Saved' : 'Added'} ${result.hostname}`, {
				position: 'bottom-center'
			});
			onSaved();
			onClose();
		} catch {
			if (!lifetime.signal.aborted) error = 'The entry couldn’t be saved.';
		} finally {
			if (!lifetime.signal.aborted) saving = false;
		}
	}
</script>

{#snippet text(
	field: 'hostname' | 'domain' | 'authId' | 'stunServer' | 'ipv4' | 'ipv6' | 'interval',
	label: string,
	help: string,
	placeholder: string,
	mono = true,
	className = ''
)}
	<FieldBlock id="{id}-{field}" {label} {help} error={problem(field)} class={className}>
		<Input
			id="{id}-{field}"
			bind:value={form[field]}
			{placeholder}
			autocomplete="off"
			spellcheck="false"
			inputmode={field === 'interval' || field === 'authId' ? 'numeric' : undefined}
			class={mono ? 'font-mono placeholder:font-sans' : ''}
			disabled={saving}
			onblur={() => touched.add(field)}
			aria-invalid={problem(field) ? true : undefined}
		/>
	</FieldBlock>
{/snippet}

<EditDialog
	title={editing ? `Edit ${editing.hostname}` : 'New Dynamic DNS Entry'}
	icon="icon-[lucide--globe]"
	description="Keep a DNS name pointed at this node’s address."
	{saving}
	changed={!(attempted && !valid)}
	{error}
	{detail}
	size="sm:max-w-2xl"
	action={editing ? 'Save Changes' : 'Add Entry'}
	busy="Checking with {providerLabel(form.provider)}…"
	onSubmit={() => void save()}
	{onClose}
>
	<FieldBlock id="{id}-provider" label="Provider" labelFor={false} error={problem('provider')}>
		<div
			role="radiogroup"
			aria-labelledby="{id}-provider-heading"
			class="grid gap-2 sm:grid-cols-2"
		>
			{#each PROVIDERS as option (option.value)}
				{@const selected = form.provider === option.value}
				<button
					type="button"
					role="radio"
					aria-checked={selected}
					disabled={saving}
					class="focus-visible:ring-ring grid gap-1 rounded-lg border p-3 text-left transition-colors focus-visible:ring-2 focus-visible:outline-none disabled:cursor-not-allowed disabled:opacity-50 {selected
						? 'border-zen-highlight-foreground bg-zen-highlight/40'
						: 'hover:bg-muted/50'}"
					onclick={() => chooseProvider(option.value)}
				>
					<span class="flex items-center gap-2 text-sm font-medium">
						<ProviderIcon provider={option.value} />
						{option.label}
					</span>
					<span class="text-muted-foreground text-xs leading-5">{option.summary}</span>
				</button>
			{/each}
		</div>
	</FieldBlock>

	{#if provider}
		<div class="grid gap-4 sm:grid-cols-2">
			{@render text(
				'hostname',
				'Hostname',
				form.provider === 'sylve'
					? 'The Sylve.app name the update token is for, like zeus.sylve.app.'
					: 'The full DNS name to keep updated, like home.example.com.',
				'Hostname',
				true,
				form.provider === 'namecheap' || form.provider === 'cloudns' ? '' : 'sm:col-span-2'
			)}
			{#if form.provider === 'namecheap'}
				{@render text(
					'domain',
					'Domain',
					'The domain as it appears in your Namecheap account, like example.com.',
					'Domain'
				)}
			{:else if form.provider === 'cloudns'}
				{@render text(
					'authId',
					'API User ID',
					'The numeric ID of the ClouDNS API user, from API & Resellers in ClouDNS.',
					'User ID'
				)}
			{/if}
			<FieldBlock
				id="{id}-token"
				label={provider.credential}
				help={keeps
					? `${provider.credentialHelp} Sylve doesn’t show the saved one; leave it empty to keep it.`
					: provider.credentialHelp}
				error={problem('token')}
				class="sm:col-span-2"
			>
				<div class="flex items-center gap-2">
					<Input
						id="{id}-token"
						type={revealed ? 'text' : 'password'}
						bind:value={form.token}
						placeholder={keeps ? 'Unchanged' : provider.credential}
						autocomplete="new-password"
						spellcheck="false"
						class="min-w-0 flex-1 font-mono placeholder:font-sans"
						disabled={saving}
						onblur={() => touched.add('token')}
						aria-invalid={problem('token') ? true : undefined}
					/>
					<Button
						type="button"
						variant="outline"
						size="icon"
						class="size-9 shrink-0"
						disabled={saving}
						onclick={() => (revealed = !revealed)}
						aria-label={revealed ? 'Hide' : 'Show'}
						aria-pressed={revealed}
					>
						<span
							class="{revealed ? 'icon-[lucide--eye-off]' : 'icon-[lucide--eye]'} size-4"
							aria-hidden="true"
						></span>
					</Button>
				</div>
			</FieldBlock>

			<FieldBlock
				id="{id}-records"
				label="Records"
				help={form.provider === 'namecheap'
					? 'Namecheap’s Dynamic DNS only updates IPv4 (A) records.'
					: 'Which addresses to publish: IPv4 (A records), IPv6 (AAAA records), or both.'}
				labelFor={false}
			>
				<Segmented
					label="Records"
					options={RECORDS}
					value={form.provider === 'namecheap' ? 'A' : form.recordType}
					disabled={saving || form.provider === 'namecheap'}
					onChange={(value) => (form.recordType = value as RecordType)}
				/>
			</FieldBlock>
			{@render text(
				'interval',
				'Check Every',
				'How often Sylve checks the address and updates the name when it changes, in minutes from 1 to 1440.',
				'Minutes'
			)}

			<FieldBlock
				id="{id}-source"
				label="Address"
				help="Where the address comes from. Public asks a STUN server for the address the internet sees, which works behind NAT. Interface uses one of this node’s interfaces. Fixed always publishes the addresses you enter."
				labelFor={false}
				class="sm:col-span-2"
			>
				<Segmented
					label="Address"
					options={SOURCES}
					value={form.sourceType}
					disabled={saving}
					onChange={(value) => (form.sourceType = value as SourceType)}
				/>
			</FieldBlock>
			{#if form.sourceType === 'stun'}
				{@render text(
					'stunServer',
					'STUN Server',
					'The server Sylve asks for the public address, as host:port. Leave it empty for stun.l.google.com:19302.',
					'Default',
					true,
					'sm:col-span-2'
				)}
			{:else if form.sourceType === 'interface'}
				<FieldBlock
					id="{id}-interfaceName"
					label="Interface"
					help="The interface whose address is published."
					error={problem('interfaceName')}
					class="sm:col-span-2"
				>
					<Select.Root
						type="single"
						value={form.interfaceName}
						disabled={saving}
						onValueChange={(value) => {
							form.interfaceName = value;
							touched.add('interfaceName');
						}}
					>
						<Select.Trigger
							id="{id}-interfaceName"
							class="bg-background h-9 w-full dark:hover:bg-input/30"
							aria-invalid={problem('interfaceName') ? true : undefined}
						>
							<span class="truncate {form.interfaceName ? '' : 'text-muted-foreground'}">
								{interfaces?.find((option) => option.value === form.interfaceName)?.label ??
									(form.interfaceName || 'Choose an Interface')}
							</span>
						</Select.Trigger>
						<Select.Content class="z-60">
							{#if interfaces === null}
								<p class="text-muted-foreground px-2 py-1.5 text-sm">Loading…</p>
							{:else}
								{#each interfaces as option (option.value)}
									<Select.Item
										value={option.value}
										label={option.label}
										disabled={option.disabled}
										title={option.description}
									>
										{option.label}
									</Select.Item>
								{:else}
									<p class="text-muted-foreground px-2 py-1.5 text-sm">No interfaces found.</p>
								{/each}
							{/if}
						</Select.Content>
					</Select.Root>
				</FieldBlock>
			{:else}
				{#if form.recordType !== 'AAAA' || form.provider === 'namecheap'}
					{@render text(
						'ipv4',
						'IPv4 Address',
						'The IPv4 address to publish.',
						'IPv4 Address',
						true,
						form.recordType === 'BOTH' && form.provider !== 'namecheap' ? '' : 'sm:col-span-2'
					)}
				{/if}
				{#if form.recordType !== 'A' && form.provider !== 'namecheap'}
					{@render text(
						'ipv6',
						'IPv6 Address',
						'The IPv6 address to publish.',
						'IPv6 Address',
						true,
						form.recordType === 'BOTH' ? '' : 'sm:col-span-2'
					)}
				{/if}
			{/if}
		</div>
		<Toggle
			id="{id}-enabled"
			label="Keep It Updated"
			help="Turn it off to stop updating the name without deleting the entry."
			checked={form.enabled}
			disabled={saving}
			onChange={(value) => (form.enabled = value)}
		/>
		<p class="text-muted-foreground text-xs leading-5">
			Sylve checks new or changed details with {provider.label} when you save.
		</p>
	{/if}
</EditDialog>
