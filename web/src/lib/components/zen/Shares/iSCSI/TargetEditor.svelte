<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { saveISCSITarget } from '$lib/api/iscsi/target';
	import { getInterfaces } from '$lib/api/network/iface';
	import { getDatasetsResult } from '$lib/api/zfs/datasets';
	import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import * as RadioGroup from '$lib/components/ui/radio-group/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import * as Tabs from '$lib/components/ui/tabs/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { ISCSIAuthMethod, ISCSITarget, ISCSITargetInput } from '$lib/types/iscsi/target';
	import { GZFSDatasetTypeSchema, type Dataset } from '$lib/types/zfs/dataset';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { onDestroy, untrack, type Snippet } from 'svelte';
	import { toast } from 'svelte-sonner';
	import {
		aliasProblem,
		authMethod,
		chapSecretProblem,
		chapUserProblem,
		fieldError,
		IQN_MAX_LENGTH,
		iqnProblem,
		nameProblem,
		pendingApply,
		portalAddressOptions,
		portalAddressProblem,
		portalKey,
		portProblem,
		requestError,
		sharedPortals,
		suggestedIQN,
		SYLVE_VOLUME,
		volumeOwners,
		type AddressOption
	} from './iscsi';
	import PortalAddressPicker from './PortalAddressPicker.svelte';
	import SecretInput from './SecretInput.svelte';
	import VolumePicker from './VolumePicker.svelte';

	let {
		hostname,
		target,
		targets,
		sessions = 0,
		readOnly = false,
		onClose,
		onSaved
	}: {
		hostname: string;
		target?: ISCSITarget;
		targets: ISCSITarget[];
		sessions?: number;
		readOnly?: boolean;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	type PortalDraft = { key: number; address: string; port: string };
	type LUNDraft = { key: number; lunNumber: string; zvol: string; available: boolean };
	type Draft = {
		name: string;
		custom: boolean;
		targetName: string;
		alias: string;
		authMethod: ISCSIAuthMethod;
		chapName: string;
		chapSecret: string;
		mutualChapName: string;
		mutualChapSecret: string;
		portals: PortalDraft[];
		luns: LUNDraft[];
	};
	type Choice<T extends string> = { value: T; label: string; icon: string; description: string };

	const AUTH_CHOICES: Choice<ISCSIAuthMethod>[] = [
		{
			value: 'None',
			label: 'None',
			icon: 'icon-[lucide--shield-off]',
			description: 'Any initiator that reaches a portal can connect'
		},
		{
			value: 'CHAP',
			label: 'CHAP',
			icon: 'icon-[lucide--key-round]',
			description: 'Initiators sign in with a user name and secret'
		},
		{
			value: 'MutualCHAP',
			label: 'Mutual CHAP',
			icon: 'icon-[lucide--shield-check]',
			description: 'Initiators sign in, and this target proves itself to them too'
		}
	];
	const TABS = [
		{ value: 'general', label: 'General', icon: 'icon-[lucide--server]' },
		{ value: 'portals', label: 'Portals', icon: 'icon-[lucide--network]' },
		{ value: 'volumes', label: 'Volumes', icon: 'icon-[lucide--hard-drive]' },
		{ value: 'auth', label: 'Authentication', icon: 'icon-[lucide--key-round]' }
	] as const;
	type Tab = (typeof TABS)[number]['value'];
	const TAB_FIELDS: Record<Tab, string[]> = {
		general: ['name', 'targetName', 'alias'],
		portals: ['portals'],
		volumes: ['luns'],
		auth: ['authMethod', 'chapName', 'chapSecret', 'mutualChapName', 'mutualChapSecret']
	};

	const id = $props.id();
	const lifetime = new AbortController();
	const saved = untrack(() => target);
	const others = untrack(() => targets.filter((entry) => entry.id !== saved?.id));
	const keepChap = saved?.authMethod === 'CHAP' || saved?.authMethod === 'MutualCHAP';
	const keepMutual = saved?.authMethod === 'MutualCHAP';
	let nextKey = 0;

	const initial: Draft = {
		name: '',
		custom: Boolean(saved),
		targetName: saved?.targetName ?? '',
		alias: saved?.alias ?? '',
		authMethod: authMethod(saved?.authMethod ?? 'None'),
		chapName: saved?.chapName ?? '',
		chapSecret: '',
		mutualChapName: saved?.mutualChapName ?? '',
		mutualChapSecret: '',
		portals: (saved ? saved.portals : sharedPortals(others)).map((portal) => ({
			key: ++nextKey,
			address: portal.address,
			port: String(portal.port)
		})),
		luns: [...(saved?.luns ?? [])]
			.sort((a, b) => a.lunNumber - b.lunNumber)
			.map((lun) => ({
				key: ++nextKey,
				lunNumber: String(lun.lunNumber),
				zvol: lun.zvol,
				available: lun.available !== false
			}))
	};

	let draft = $state<Draft>(structuredClone(initial));
	let touched = $state<Record<string, boolean>>({});
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let serverErrors = $state<Record<string, { message: string; value: string }>>({});
	let tab = $state<Tab>('general');
	let confirming = $state(false);
	let locked = $derived(saving || readOnly);

	let volumes = $state<Dataset[] | null>(null);
	let volumesFailed = $state(false);
	let addresses = $state<AddressOption[] | null>(null);

	let iqn = $derived(effectiveName(draft));
	let title = $derived(saved?.targetName ?? '');
	let changed = $derived(
		!saved || JSON.stringify(normalized(draft)) !== JSON.stringify(normalized(initial))
	);
	let problems = $derived<Record<string, string>>({
		name: !draft.custom ? nameProblem(draft.name) || duplicateProblem() : '',
		targetName: draft.custom ? targetNameProblem() : '',
		alias: aliasProblem(draft.alias),
		portals: portalsProblem(),
		luns: lunsProblem(),
		chapName: draft.authMethod === 'None' ? '' : chapUserProblem(draft.chapName),
		chapSecret: draft.authMethod === 'None' ? '' : chapSecretProblem(draft.chapSecret, keepChap),
		mutualChapName: draft.authMethod === 'MutualCHAP' ? chapUserProblem(draft.mutualChapName) : '',
		mutualChapSecret:
			draft.authMethod === 'MutualCHAP' ? chapSecretProblem(draft.mutualChapSecret, keepMutual) : ''
	});
	let valid = $derived(Object.values(problems).every((problem) => !problem));
	let volumeChoices = $derived.by(() => {
		const used = volumeOwners(others);
		const added = draft.luns.map((lun) => lun.zvol);
		return (volumes ?? [])
			.filter((volume) => !added.includes(volume.name) && !SYLVE_VOLUME.test(volume.name))
			.sort((a, b) => a.name.localeCompare(b.name))
			.map((volume) => ({
				name: volume.name,
				size: formatBytesBinary(Number(volume.properties?.volsize ?? 0)),
				reason: used[volume.name]
					? `Used by ${used[volume.name]}`
					: volume.properties?.volmode === 'none'
						? 'It has no device (volume mode is Hidden)'
						: ''
			}))
			.sort((a, b) => Number(Boolean(a.reason)) - Number(Boolean(b.reason)));
	});

	function effectiveName(value: Draft): string {
		return (value.custom ? value.targetName : suggestedIQN(hostname, value.name)).trim();
	}

	function duplicateProblem(): string {
		const name = effectiveName(draft).toLowerCase();
		if (name.length > IQN_MAX_LENGTH)
			return `The IQN would be longer than ${IQN_MAX_LENGTH} characters`;
		return others.some((other) => other.targetName.toLowerCase() === name)
			? 'Another target uses this IQN'
			: '';
	}

	function targetNameProblem(): string {
		const name = draft.targetName.trim().toLowerCase();
		if (!saved || name !== saved.targetName.toLowerCase()) {
			const problem = iqnProblem(draft.targetName);
			if (problem) return problem;
		}
		return duplicateProblem();
	}

	function portalProblem(portal: PortalDraft): string {
		return portalAddressProblem(portal.address) || portProblem(portal.port);
	}

	function portalsProblem(): string {
		const keys = draft.portals.map((portal) => portalKey(portal.address, portal.port));
		for (const [index, portal] of draft.portals.entries()) {
			const problem = portalProblem(portal);
			if (problem) return `Portal ${index + 1}: ${problem}`;
			if (keys.indexOf(keys[index]) !== index) return `Portal ${index + 1} is listed twice`;
		}
		return '';
	}

	function lunNumberProblem(lun: LUNDraft): string {
		const value = lun.lunNumber.trim();
		return /^\d+$/.test(value) && Number(value) <= 1023 ? '' : 'Use a number from 0 to 1023';
	}

	function lunsProblem(): string {
		const numbers = draft.luns.map((lun) => Number(lun.lunNumber));
		for (const [index, lun] of draft.luns.entries()) {
			const problem = lunNumberProblem(lun);
			if (problem) return `${lun.zvol}: ${problem}`;
			if (numbers.indexOf(numbers[index]) !== index) return `LUN ${numbers[index]} is used twice`;
		}
		return '';
	}

	function normalized(value: Draft) {
		const method = value.authMethod;
		return {
			targetName: effectiveName(value).toLowerCase(),
			alias: value.alias.trim(),
			authMethod: method,
			chapName: method === 'None' ? '' : value.chapName.trim(),
			chapSecret: method === 'None' ? '' : value.chapSecret,
			mutualChapName: method === 'MutualCHAP' ? value.mutualChapName.trim() : '',
			mutualChapSecret: method === 'MutualCHAP' ? value.mutualChapSecret : '',
			portals: value.portals.map((portal) => portalKey(portal.address, portal.port)).sort(),
			luns: value.luns.map((lun) => `${Number(lun.lunNumber)}|${lun.zvol}`).sort()
		};
	}

	function disruptive(): boolean {
		if (!saved || sessions === 0) return false;
		const before = normalized(initial);
		const after = normalized(draft);
		return (
			before.targetName !== after.targetName ||
			before.authMethod !== after.authMethod ||
			before.chapName !== after.chapName ||
			before.mutualChapName !== after.mutualChapName ||
			after.chapSecret !== '' ||
			after.mutualChapSecret !== '' ||
			JSON.stringify(before.portals) !== JSON.stringify(after.portals) ||
			before.luns.some((lun) => !after.luns.includes(lun))
		);
	}

	function fieldValue(key: string): string {
		switch (key) {
			case 'name':
				return draft.name;
			case 'targetName':
				return draft.targetName;
			case 'alias':
				return draft.alias;
			case 'portals':
				return JSON.stringify(normalized(draft).portals);
			case 'luns':
				return JSON.stringify(normalized(draft).luns);
			case 'authMethod':
				return draft.authMethod;
		}
		return key in draft ? String(draft[key as keyof Draft]) : '';
	}

	function problem(key: string): string {
		const server = serverErrors[key];
		if (server && server.value === fieldValue(key)) return server.message;
		const value = problems[key] ?? '';
		if (!value || attempted) return value;
		if (key === 'portals' || key === 'luns') return touched[key] ? value : '';
		const current = fieldValue(key);
		return touched[key] && current.trim() ? value : '';
	}

	function tabHasError(value: Tab): boolean {
		return TAB_FIELDS[value].some((key) => problem(key));
	}

	async function loadVolumes() {
		volumesFailed = false;
		const result = await getDatasetsResult(
			GZFSDatasetTypeSchema.enum.VOLUME,
			hostname,
			lifetime.signal
		).catch(() => null);
		if (lifetime.signal.aborted) return;
		if (!result || isAPIResponse(result)) volumesFailed = true;
		else volumes = result;
	}

	async function loadAddresses() {
		const result = await getInterfaces({ hostname, signal: lifetime.signal }).catch(() => null);
		if (lifetime.signal.aborted) return;
		addresses = portalAddressOptions(!result || isAPIResponse(result) ? [] : result);
	}

	void loadVolumes();
	void loadAddresses();
	onDestroy(() => lifetime.abort());

	function addPortal() {
		draft.portals = [...draft.portals, { key: ++nextKey, address: '', port: '3260' }];
	}

	function addVolume(zvol: string) {
		const used = draft.luns.map((lun) => Number(lun.lunNumber));
		let number = 0;
		while (used.includes(number)) number++;
		draft.luns = [
			...draft.luns,
			{ key: ++nextKey, lunNumber: String(number), zvol, available: true }
		];
		touched.luns = true;
	}

	function reset() {
		if (locked) return;
		draft = structuredClone(initial);
		touched = {};
		attempted = false;
		saveError = '';
		serverErrors = {};
	}

	function input(): ISCSITargetInput {
		const value = normalized(draft);
		return {
			targetName: effectiveName(draft),
			alias: value.alias,
			authMethod: value.authMethod,
			chapName: value.chapName,
			chapSecret: value.chapSecret,
			mutualChapName: value.mutualChapName,
			mutualChapSecret: value.mutualChapSecret,
			portals: draft.portals.map((portal) => ({
				address: portal.address.trim(),
				port: Number(portal.port)
			})),
			luns: draft.luns.map((lun) => ({ lunNumber: Number(lun.lunNumber), zvol: lun.zvol }))
		};
	}

	function submit(event: SubmitEvent) {
		event.preventDefault();
		if (readOnly) return;
		attempted = true;
		if (saving || !valid || !changed) {
			if (!tabHasError(tab)) {
				const next = TABS.find((entry) => tabHasError(entry.value));
				if (next) tab = next.value;
			}
			return;
		}
		if (disruptive()) {
			confirming = true;
			return;
		}
		void save();
	}

	async function save() {
		confirming = false;
		saving = true;
		saveError = '';
		const name = iqn.toLowerCase();
		try {
			const response = await saveISCSITarget(saved?.id ?? null, input(), {
				hostname,
				signal: lifetime.signal
			});
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				if (pendingApply(response)) {
					toast.warning('Saved, but the iSCSI service couldn’t apply it yet.', {
						position: 'bottom-center'
					});
				} else {
					toast.success(saved ? `${name} saved` : `${name} created`, {
						position: 'bottom-center'
					});
				}
				onSaved();
				onClose();
				return;
			}
			const detail = fieldError(response);
			const key = detail?.field === 'targetName' && !draft.custom ? 'name' : (detail?.field ?? '');
			if (detail && key) {
				serverErrors[key] = { message: detail.message, value: fieldValue(key) };
				const owner = TABS.find((entry) => TAB_FIELDS[entry.value].includes(key));
				if (owner) tab = owner.value;
			} else {
				saveError = requestError(response, 'The target couldn’t be saved.');
			}
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			saveError = 'The target couldn’t be saved.';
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
			class="z-60 max-w-64 text-left leading-5"
		>
			{description}
		</Tooltip.Content>
	</Tooltip.Root>
{/snippet}

{#snippet label(key: string, text: string, description?: string)}
	{@const error = problem(key)}
	<div class="flex min-h-5 items-center justify-between gap-2">
		<div class="flex min-w-0 flex-wrap items-baseline gap-x-1">
			<Label for="{id}-{key}">{text}</Label>
			{#if error}
				<span id="{id}-{key}-error" class="text-destructive text-xs">({error})</span>
			{/if}
		</div>
		{#if description}{@render hint(text, description)}{/if}
	</div>
{/snippet}

{#snippet heading(key: string, text: string, description: string)}
	{@const error = problem(key)}
	<div class="flex min-h-5 items-center justify-between gap-2">
		<div class="flex min-w-0 flex-wrap items-baseline gap-x-1">
			<h3 id="{id}-{key}-heading" class="text-sm font-medium">{text}</h3>
			{#if error}
				<span id="{id}-{key}-error" class="text-destructive text-xs">({error})</span>
			{/if}
		</div>
		{@render hint(text, description)}
	</div>
{/snippet}

{#snippet textField(
	key: string,
	text: string,
	value: string,
	onInput: (value: string) => void,
	placeholder: string,
	description: string,
	mono = false
)}
	{@const error = problem(key)}
	<div class="min-w-0 space-y-2">
		{@render label(key, text, description)}
		<Input
			id="{id}-{key}"
			{value}
			{placeholder}
			disabled={locked}
			autocomplete="off"
			autocapitalize="off"
			spellcheck={false}
			class={mono ? 'font-mono' : ''}
			oninput={(event) => onInput(event.currentTarget.value)}
			onblur={() => (touched[key] = true)}
			aria-invalid={error ? true : undefined}
			aria-describedby={error ? `${id}-${key}-error` : undefined}
		/>
	</div>
{/snippet}

{#snippet scroller(text: string, content: Snippet)}
	<ScrollArea
		class="h-full"
		fade
		scrollbarYClasses="hidden"
		viewportProps={{
			class: 'overscroll-contain',
			role: 'region',
			'aria-label': text,
			tabindex: 0
		}}
	>
		<div class="px-4 pb-4">{@render content()}</div>
	</ScrollArea>
{/snippet}

{#snippet general()}
	<div class="grid gap-4">
		{#if saved}
			{@render textField(
				'targetName',
				'IQN',
				draft.targetName,
				(value) => (draft.targetName = value),
				'iqn.2026-11.com.example:disk',
				'The name initiators use to find this target. Renaming it disconnects connected initiators, and they need the new name.',
				true
			)}
		{:else}
			<div class="flex items-center justify-between gap-3 rounded-md border px-3 py-2">
				<div class="flex min-w-0 items-center gap-2">
					<Checkbox
						id="{id}-custom"
						checked={draft.custom}
						disabled={locked}
						onCheckedChange={(checked) => {
							draft.custom = checked === true;
							if (draft.custom && !draft.targetName) draft.targetName = iqn.toLowerCase();
						}}
					/>
					<Label for="{id}-custom">Enter a Full IQN</Label>
				</div>
				{@render hint(
					'Enter a Full IQN',
					'Use your own IQN, for example one under your organization’s domain, instead of the one Sylve builds from the name.'
				)}
			</div>
			{#if draft.custom}
				{@render textField(
					'targetName',
					'IQN',
					draft.targetName,
					(value) => (draft.targetName = value),
					'iqn.2026-11.com.example:disk',
					'The name initiators use to find this target, like iqn.2026-11.com.example:disk.',
					true
				)}
			{:else}
				<div class="min-w-0 space-y-2">
					{@render textField(
						'name',
						'Name',
						draft.name,
						(value) => (draft.name = value),
						'Postgres',
						'A short name for the target. Sylve turns it into a full IQN that includes this node’s name.'
					)}
					<p class="text-muted-foreground truncate font-mono text-xs" aria-live="polite">
						<span class="sr-only">IQN: </span>{iqn.toLowerCase()}
					</p>
				</div>
			{/if}
		{/if}
		{@render textField(
			'alias',
			'Alias',
			draft.alias,
			(value) => (draft.alias = value),
			'Database Storage',
			'An optional friendly name that initiators may show next to the IQN.'
		)}
	</div>
{/snippet}

{#snippet addPortalButton()}
	{#if !readOnly}
		<div class="flex justify-end">
			<Button
				type="button"
				variant="outline"
				class="h-9 gap-2"
				disabled={locked}
				onclick={addPortal}
			>
				<span class="icon-[lucide--plus] size-4" aria-hidden="true"></span>Add Portal
			</Button>
		</div>
	{/if}
{/snippet}

{#snippet portals()}
	<section class="space-y-3" aria-labelledby="{id}-portals-heading">
		{@render heading(
			'portals',
			'Portals',
			'The addresses and ports initiators connect to. Targets can share a portal, but All Addresses can’t share a port with a specific address.'
		)}
		{#if draft.portals.length === 0}
			<p
				class="text-muted-foreground rounded-lg border border-dashed px-4 py-6 text-center text-sm"
			>
				No portals. Initiators can’t reach this target until you add one.
			</p>
		{:else}
			<ul class="space-y-2" aria-label="Portals">
				{#each draft.portals as portal, index (portal.key)}
					{@const invalid = (attempted || touched.portals) && Boolean(portalProblem(portal))}
					<li class="grid grid-cols-[minmax(0,1fr)_6rem_auto] items-center gap-2">
						<PortalAddressPicker
							id="{id}-portal-{portal.key}"
							value={portal.address}
							options={addresses ?? []}
							loading={addresses === null}
							disabled={locked}
							{invalid}
							label="Portal {index + 1} address"
							onChange={(value) => {
								portal.address = value;
								touched.portals = true;
							}}
						/>
						<Input
							value={portal.port}
							inputmode="numeric"
							placeholder="3260"
							disabled={locked}
							class="font-mono"
							aria-label="Portal {index + 1} port"
							aria-invalid={invalid && Boolean(portProblem(portal.port)) ? true : undefined}
							aria-describedby={problem('portals') ? `${id}-portals-error` : undefined}
							oninput={(event) => (portal.port = event.currentTarget.value)}
							onblur={() => (touched.portals = true)}
						/>
						{#if !readOnly}
							<Button
								type="button"
								variant="outline"
								size="icon"
								class="size-9"
								disabled={locked}
								aria-label="Remove portal {index + 1}"
								onclick={() => {
									draft.portals = draft.portals.filter((entry) => entry.key !== portal.key);
									touched.portals = true;
								}}
							>
								<span class="icon-[lucide--x] size-4" aria-hidden="true"></span>
							</Button>
						{/if}
					</li>
				{/each}
			</ul>
		{/if}
		{@render addPortalButton()}
	</section>
{/snippet}

{#snippet addVolumeButton()}
	{#if !readOnly}
		<div class="flex justify-end">
			<VolumePicker
				choices={volumeChoices}
				loading={volumes === null && !volumesFailed}
				failed={volumesFailed}
				disabled={locked}
				onRetry={() => void loadVolumes()}
				onAdd={addVolume}
			/>
		</div>
	{/if}
{/snippet}

{#snippet volumeList()}
	<section class="space-y-3" aria-labelledby="{id}-luns-heading">
		{@render heading(
			'luns',
			'Volumes',
			'The ZFS volumes this target shares. Each one appears to initiators as a disk with its own LUN number.'
		)}
		{#if draft.luns.length === 0}
			<p
				class="text-muted-foreground rounded-lg border border-dashed px-4 py-6 text-center text-sm"
			>
				No volumes. Add one to share it with initiators.
			</p>
		{:else}
			<ul class="space-y-2" aria-label="Volumes">
				{#each draft.luns as lun (lun.key)}
					<li
						class="grid grid-cols-[5rem_minmax(0,1fr)_auto] items-center gap-2 rounded-md border px-2 py-1.5"
					>
						<Input
							value={lun.lunNumber}
							inputmode="numeric"
							disabled={locked}
							class="h-8 font-mono"
							aria-label="LUN number for {lun.zvol}"
							aria-invalid={(attempted || touched.luns) && lunNumberProblem(lun) ? true : undefined}
							aria-describedby={problem('luns') ? `${id}-luns-error` : undefined}
							oninput={(event) => (lun.lunNumber = event.currentTarget.value)}
							onblur={() => (touched.luns = true)}
						/>
						<div class="flex min-w-0 items-center gap-2">
							<span class="min-w-0 truncate font-mono text-sm">{lun.zvol}</span>
							{#if !lun.available}
								<Tooltip.Root delayDuration={500}>
									<Tooltip.Trigger
										type="button"
										class="focus-visible:ring-ring inline-flex shrink-0 cursor-help items-center rounded-sm focus-visible:ring-2 focus-visible:outline-none"
									>
										<span
											class="icon-[lucide--triangle-alert] size-4 text-amber-600 dark:text-amber-400"
											aria-hidden="true"
										></span>
										<span class="sr-only">Missing or without a device</span>
									</Tooltip.Trigger>
									<Tooltip.Content side="top" sideOffset={6} class="z-60 max-w-64 text-left">
										This volume is missing or has no device. Target changes can’t be applied until
										it’s back or removed here.
									</Tooltip.Content>
								</Tooltip.Root>
							{/if}
						</div>
						{#if !readOnly}
							<Button
								type="button"
								variant="ghost"
								size="icon"
								class="size-8"
								disabled={locked}
								aria-label="Remove {lun.zvol}"
								onclick={() => {
									draft.luns = draft.luns.filter((entry) => entry.key !== lun.key);
									touched.luns = true;
								}}
							>
								<span class="icon-[lucide--x] size-4" aria-hidden="true"></span>
							</Button>
						{/if}
					</li>
				{/each}
			</ul>
		{/if}
		{@render addVolumeButton()}
	</section>
{/snippet}

{#snippet credentials(
	prefix: 'chap' | 'mutualChap',
	userText: string,
	secretText: string,
	description: string,
	keep: boolean
)}
	{@const nameKey = `${prefix}Name`}
	{@const secretKey = `${prefix}Secret`}
	{@const secretError = problem(secretKey)}
	<div class="grid gap-4 sm:grid-cols-2">
		{@render textField(
			nameKey,
			userText,
			prefix === 'chap' ? draft.chapName : draft.mutualChapName,
			(value) => {
				if (prefix === 'chap') draft.chapName = value;
				else draft.mutualChapName = value;
			},
			prefix === 'chap' ? 'Initiator' : 'Target',
			description
		)}
		<div class="min-w-0 space-y-2">
			{@render label(secretKey, secretText, 'CHAP secrets are 12 to 16 printable characters.')}
			<SecretInput
				id="{id}-{secretKey}"
				value={prefix === 'chap' ? draft.chapSecret : draft.mutualChapSecret}
				placeholder={keep ? 'Unchanged' : '12 to 16 Characters'}
				disabled={locked}
				invalid={Boolean(secretError)}
				describedBy={secretError ? `${id}-${secretKey}-error` : undefined}
				onChange={(value) => {
					if (prefix === 'chap') draft.chapSecret = value;
					else draft.mutualChapSecret = value;
				}}
				onBlur={() => (touched[secretKey] = true)}
			/>
		</div>
	</div>
{/snippet}

{#snippet authentication()}
	<div class="space-y-5">
		<section class="space-y-3" aria-labelledby="{id}-authMethod-heading">
			{@render heading(
				'authMethod',
				'Authentication',
				'How initiators prove who they are. Changing it disconnects connected initiators until they use the new settings.'
			)}
			<RadioGroup.Root
				value={draft.authMethod}
				onValueChange={(value) => (draft.authMethod = authMethod(value))}
				disabled={locked}
				class="grid gap-2 sm:grid-cols-3"
				aria-labelledby="{id}-authMethod-heading"
			>
				{#each AUTH_CHOICES as choice (choice.value)}
					<label
						for="{id}-auth-{choice.value}"
						class="group has-[[data-state=checked]]:border-primary has-[[data-state=checked]]:bg-muted/40 flex min-w-0 cursor-pointer flex-col gap-2 rounded-lg border p-3 has-[:disabled]:cursor-not-allowed has-[:disabled]:opacity-70"
					>
						<span class="flex items-center justify-between gap-2">
							<span
								class="bg-muted text-muted-foreground group-has-[[data-state=checked]]:bg-zen-highlight group-has-[[data-state=checked]]:text-zen-highlight-foreground flex size-8 items-center justify-center rounded-md"
								aria-hidden="true"
							>
								<span class="{choice.icon} size-4"></span>
							</span>
							<RadioGroup.Item value={choice.value} id="{id}-auth-{choice.value}" />
						</span>
						<span class="min-w-0 space-y-1">
							<span class="block text-sm leading-tight font-medium">{choice.label}</span>
							<span class="text-muted-foreground block text-xs leading-snug"
								>{choice.description}</span
							>
						</span>
					</label>
				{/each}
			</RadioGroup.Root>
		</section>
		{#if draft.authMethod !== 'None'}
			{@render credentials(
				'chap',
				'Initiator User',
				'Initiator Secret',
				'The user name initiators sign in with.',
				keepChap
			)}
		{/if}
		{#if draft.authMethod === 'MutualCHAP'}
			{@render credentials(
				'mutualChap',
				'Target User',
				'Target Secret',
				'The user name this target presents back to initiators.',
				keepMutual
			)}
		{/if}
	</div>
{/snippet}

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open && !saving) onClose();
	}}
>
	<Dialog.Content
		class="flex h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 sm:h-[min(38rem,90dvh)] sm:max-w-3xl"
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
							{saved ? (readOnly ? title : `Edit Target — ${title}`) : 'New Target'}
						</span>
					</Dialog.Title>
					<Dialog.Description class="sr-only">
						{readOnly
							? `The settings of the iSCSI target ${title}.`
							: saved
								? `Change the settings of the iSCSI target ${title}.`
								: 'Share ZFS volumes over iSCSI.'}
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
			<Tabs.Root bind:value={tab} class="min-h-0 min-w-0 flex-1 gap-0">
				<div class="shrink-0 px-4 pt-4">
					<Tabs.List class="mb-4 w-full">
						{#each TABS as entry (entry.value)}
							{@const error = tabHasError(entry.value)}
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
				<Tabs.Content value="portals" class="mt-0 min-h-0" tabindex={-1}>
					{@render scroller('Portals', portals)}
				</Tabs.Content>
				<Tabs.Content value="volumes" class="mt-0 min-h-0" tabindex={-1}>
					{@render scroller('Volumes', volumeList)}
				</Tabs.Content>
				<Tabs.Content value="auth" class="mt-0 min-h-0" tabindex={-1}>
					{@render scroller('Authentication', authentication)}
				</Tabs.Content>
			</Tabs.Root>
			{#if saveError}
				<p class="text-destructive shrink-0 border-t px-4 py-3 text-sm break-words" role="alert">
					{saveError}
				</p>
			{/if}
			<div class="flex shrink-0 items-center justify-between gap-3 border-t p-4">
				{#if readOnly}
					<p class="text-muted-foreground text-sm">You can view this target but not change it.</p>
					<Dialog.Close>
						{#snippet child({ props })}
							<Button {...props} variant="outline" class="h-9">Close</Button>
						{/snippet}
					</Dialog.Close>
				{:else}
					<Button
						type="button"
						variant="outline"
						class="h-9"
						disabled={saving || (Boolean(saved) && !changed)}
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
						{/if}
						{#if saved}
							{saving ? 'Saving…' : 'Save Changes'}
						{:else}
							{saving ? 'Creating…' : 'Create Target'}
						{/if}
					</Button>
				{/if}
			</div>
		</form>
	</Dialog.Content>
</Dialog.Root>

{#if confirming}
	<AlertDialog.Root
		open
		onOpenChange={(open) => {
			if (!open) confirming = false;
		}}
	>
		<AlertDialog.Content>
			<AlertDialog.Header class="text-left">
				<AlertDialog.Title>Disconnect Initiators?</AlertDialog.Title>
				<AlertDialog.Description class="text-pretty">
					{sessions === 1 ? 'An initiator is' : `${sessions} initiators are`} connected to this target.
					These changes can disconnect {sessions === 1 ? 'it' : 'them'}, and {sessions === 1
						? 'it'
						: 'they'} may need new settings to connect again.
				</AlertDialog.Description>
			</AlertDialog.Header>
			<AlertDialog.Footer>
				<AlertDialog.Cancel>Cancel</AlertDialog.Cancel>
				<AlertDialog.Action onclick={() => void save()}>Save Anyway</AlertDialog.Action>
			</AlertDialog.Footer>
		</AlertDialog.Content>
	</AlertDialog.Root>
{/if}
