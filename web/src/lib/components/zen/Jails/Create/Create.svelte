<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { getNextGuestID } from '$lib/api/cluster/cluster';
	import { getBasicInfoResult } from '$lib/api/info/basic';
	import { getCPUInfoResult } from '$lib/api/info/cpu';
	import { createBootstrap, getBootstraps } from '$lib/api/jail/bootstrap';
	import { getJailZFSSources, newJail, validateNewJail } from '$lib/api/jail/jail';
	import { getNetworkObjects } from '$lib/api/network/object';
	import { getSwitches } from '$lib/api/network/switch';
	import { getLifecycleTask } from '$lib/api/task/lifecycle';
	import { getDownloadsResult } from '$lib/api/utilities/downloader';
	import { getSimpleVMs } from '$lib/api/vm/vm';
	import { getDatasetsResult } from '$lib/api/zfs/datasets';
	import { getPoolsResult } from '$lib/api/zfs/pool';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import { Progress } from '$lib/components/ui/progress/index.js';
	import * as RadioGroup from '$lib/components/ui/radio-group/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import { allowed, hostDetail, nodePath } from '$lib/stores/permissions.svelte';
	import type { BootstrapEntry } from '$lib/types/jail/bootstrap';
	import { ExecPhaseDefs, JailCreationAcceptedSchema, type Jail } from '$lib/types/jail/jail';
	import type { NetworkObject } from '$lib/types/network/object';
	import { isSwitchList, type SwitchList } from '$lib/types/network/switch';
	import { isLifecycleTaskActive, type LifecycleTask } from '$lib/types/task/lifecycle';
	import type { Download } from '$lib/types/utilities/downloader';
	import { GZFSDatasetTypeSchema, type Dataset } from '$lib/types/zfs/dataset';
	import { formatBytesBinary, parseSizeInputToBytes } from '$lib/utils/bytes';
	import { isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import {
		defaultJailAllowedOptions,
		generateSimpleLinuxFSTab,
		resolveJailRootPreview
	} from '$lib/utils/jail/jail';
	import { isValidMACAddress } from '$lib/utils/string';
	import { onDestroy, onMount, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import Picker from '../../Datacenter/Permissions/Picker.svelte';
	import { typing } from '../../typing.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import Toggle from '../../VMs/Create/Toggle.svelte';
	import { exactSize, TYPES } from '../jails';
	import {
		ADDRESS_MODES,
		ALLOWED_OPTIONS,
		BOOTSTRAP_PHASES,
		baseChoices,
		createError,
		createRequest,
		DNS_PRESETS,
		FIELD_KEYS,
		FIELD_STEP,
		hasStepProblems,
		INHERIT,
		initialDraft,
		NONE,
		objectOptions,
		PHASES,
		phaseOf,
		poolOf,
		problems,
		STEPS,
		switchChoices,
		typedAddress,
		type AddressMode,
		type Context,
		type Draft,
		type Field,
		type Step
	} from './create';

	let {
		hostname,
		jails,
		onClose,
		onCreated
	}: {
		hostname: string;
		jails: Jail[];
		onClose: () => void;
		onCreated: () => void;
	} = $props();

	const id = $props.id();
	const lifetime = new AbortController();
	const host = untrack(() => hostname);
	const others = untrack(() => jails);
	const hostAdmin = allowed('Sys.Modify', nodePath(host));

	let ready = $state(false);
	let pools = $state.raw<{ name: string; free: number }[]>([]);
	let downloads = $state.raw<Download[]>([]);
	let bootstraps = $state.raw<BootstrapEntry[]>([]);
	let sources = $state.raw<Dataset[] | null>(null);
	let filesystems = $state.raw<Dataset[]>([]);
	let switches = $state.raw<SwitchList | null>(null);
	let objects = $state.raw<NetworkObject[]>([]);
	let vmIds = $state.raw<number[]>([]);
	let logicalCores = $state(0);
	let devfsDisabled = $state(false);
	let draft = $state<Draft>(initialDraft());
	let step = $state<Step>('basics');
	const touched = new SvelteSet<Field>();
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let serverErrors = $state<Partial<Record<Field, { message: string; value: string }>>>({});
	const downloading = new SvelteSet<string>();
	let dnsPreset = $state('');
	let accepted = $state.raw<{ taskId: number; ctId: number; name: string } | null>(null);
	let task = $state.raw<LifecycleTask | null>(null);
	let taskFailure = $state('');

	let context = $derived<Context>({
		jails: others,
		guestIds: new Set([...others.map((jail) => jail.ctId), ...vmIds]),
		pools: pools.map((pool) => ({
			name: pool.name,
			free: pool.free,
			blocked: allowed('Datastore.AllocateSpace', `/storage/${pool.name}`)
				? ''
				: 'You can’t use space on this pool'
		})),
		bases: baseChoices(downloads, bootstraps),
		datasets: sources ?? [],
		switches: switchChoices(switches, (name) => allowed('Network.Use', `/switch/${name}`)),
		canInherit: hostAdmin,
		logicalCores,
		root: resolveJailRootPreview(filesystems, draft.pool, Number(draft.ctId)) ?? ''
	});
	let issues = $derived(problems(draft, context));
	let valid = $derived(Object.values(issues).every((issue) => !issue));
	let index = $derived(STEPS.findIndex((entry) => entry.id === step));
	let last = $derived(index === STEPS.length - 1);
	let onSwitch = $derived(draft.network !== NONE && draft.network !== INHERIT);
	let chosenSwitch = $derived(context.switches.find((entry) => entry.value === draft.network));
	let jailRoot = $derived(resolveJailRootPreview(filesystems, draft.pool, Number(draft.ctId)));
	let allowedChoices = $derived(
		devfsDisabled
			? ALLOWED_OPTIONS.filter((option) => option.value !== 'allow.mount.devfs')
			: ALLOWED_OPTIONS
	);
	let pending = $derived(
		bootstraps.filter(
			(entry) => !entry.endOfLife && (!entry.exists || entry.status !== 'completed')
		)
	);
	let downloadingAny = $derived(
		bootstraps.some((entry) => entry.status === 'running' || entry.status === 'pending')
	);

	async function loadBootstraps(pool: string) {
		if (!pool) {
			bootstraps = [];
			return;
		}
		const result = await getBootstraps(pool, { hostname: host, signal: lifetime.signal }).catch(
			() => null
		);
		if (lifetime.signal.aborted || draft.pool !== pool) return;
		bootstraps = Array.isArray(result) ? result : [];
	}

	onMount(async () => {
		const signal = lifetime.signal;
		const [poolList, downloadList, switchList, objectList, vms, next, cpu, info, datasets] =
			await Promise.all([
				getPoolsResult(false, { hostname: host, signal }).catch(() => null),
				getDownloadsResult({ hostname: host, signal }).catch(() => null),
				getSwitches(host, signal).catch(() => null),
				hostDetail(host, () => getNetworkObjects(host), []).catch(() => []),
				getSimpleVMs(host, signal).catch(() => []),
				getNextGuestID().catch(() => 0),
				hostDetail(host, () => getCPUInfoResult({ hostname: host, signal }), null).catch(
					() => null
				),
				getBasicInfoResult({ hostname: host, signal }).catch(() => null),
				getDatasetsResult(GZFSDatasetTypeSchema.enum.FILESYSTEM, host, signal).catch(() => null)
			]);
		if (signal.aborted) return;
		pools = Array.isArray(poolList)
			? poolList.map((pool) => ({ name: pool.name, free: pool.free }))
			: [];
		downloads = Array.isArray(downloadList) ? downloadList : [];
		switches = switchList && isSwitchList(switchList) ? switchList : null;
		objects = Array.isArray(objectList) ? objectList : [];
		vmIds = Array.isArray(vms) ? vms.map((vm) => vm.rid) : [];
		logicalCores = cpu && !isAPIResponse(cpu) ? cpu.logicalCores : 0;
		devfsDisabled = info && !isAPIResponse(info) ? info.devFSDisabled : false;
		draft.allowed = defaultJailAllowedOptions(draft.type, devfsDisabled);
		filesystems = Array.isArray(datasets) ? datasets : [];
		draft.ctId = typeof next === 'number' && next > 0 ? String(next) : '';
		const usable = context.pools.filter((pool) => !pool.blocked);
		if (usable.length === 1) {
			draft.pool = usable[0].name;
			await loadBootstraps(draft.pool);
		}
		ready = true;
	});

	const poll = setInterval(() => {
		if (downloadingAny) void loadBootstraps(draft.pool);
		if (accepted && (!task || isLifecycleTaskActive(task))) void followTask();
	}, 2000);
	onDestroy(() => {
		clearInterval(poll);
		lifetime.abort();
	});

	async function loadSources() {
		if (sources !== null) return;
		const result = await getJailZFSSources(host, lifetime.signal).catch(() => null);
		if (!lifetime.signal.aborted) sources = Array.isArray(result) ? result : [];
	}

	function fieldValue(field: Field): string {
		return JSON.stringify(FIELD_KEYS[field].map((key) => draft[key]));
	}

	function problem(field: Field): string {
		const server = serverErrors[field];
		if (server && server.value === fieldValue(field)) return server.message;
		const issue = issues[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return touched.has(field) && issue !== 'Required' ? issue : '';
	}

	function stepFlagged(target: Step): boolean {
		return (Object.keys(FIELD_STEP) as Field[]).some(
			(field) => FIELD_STEP[field] === target && Boolean(problem(field))
		);
	}

	function described(field: Field): string | undefined {
		return problem(field) ? `${id}-${field}-error` : undefined;
	}

	function go(offset: number) {
		const next = STEPS[index + offset];
		if (next) step = next.id;
	}

	function onSubmit(event: SubmitEvent) {
		event.preventDefault();
		if (!last) go(1);
		else void create();
	}

	function setText(key: keyof Draft, value: string) {
		(draft as Record<keyof Draft, unknown>)[key] = value;
	}

	function setType(type: Draft['type']) {
		draft.type = type;
		draft.allowed = defaultJailAllowedOptions(type, devfsDisabled);
		if (type === 'linux') {
			if (draft.ipv4Mode === 'auto') draft.ipv4Mode = 'off';
			if (draft.ipv6Mode === 'auto') draft.ipv6Mode = 'off';
		}
	}

	function setPool(pool: string) {
		draft.pool = pool;
		draft.base = '';
		bootstraps = [];
		void loadBootstraps(pool);
	}

	function setNetwork(value: string) {
		draft.network = value;
		draft.mac = '';
		draft.ipv4 = '';
		draft.ipv4Gateway = '';
		draft.ipv6 = '';
		draft.ipv6Gateway = '';
		draft.vlanMode = '';
		draft.vlanUntagged = '';
		draft.vlanTagged = '';
		if (value !== NONE && value !== INHERIT && draft.type === 'linux') {
			draft.ipv4Mode = 'static';
		}
	}

	async function download(entry: BootstrapEntry) {
		const key = `${entry.pool}:${entry.name}`;
		if (downloading.has(key)) return;
		downloading.add(key);
		try {
			const response = await createBootstrap(
				{ pool: entry.pool, major: entry.major, minor: entry.minor, type: entry.type },
				{ hostname: host }
			);
			if (isAPIResponse(response) && response.status !== 'success') {
				toast.error(`${entry.label} couldn’t be downloaded`, { position: 'bottom-center' });
				return;
			}
			toast.success(`Downloading ${entry.label}…`, { position: 'bottom-center' });
			await loadBootstraps(entry.pool);
		} catch {
			toast.error(`${entry.label} couldn’t be downloaded`, { position: 'bottom-center' });
		} finally {
			downloading.delete(key);
		}
	}

	async function followTask() {
		if (!accepted) return;
		const result = await getLifecycleTask(accepted.taskId, host, lifetime.signal).catch(() => null);
		if (lifetime.signal.aborted || !result) return;
		if (isAPIResponse(result)) {
			taskFailure = 'Sylve couldn’t read the creation progress. It keeps going in the background.';
			return;
		}
		const before = task;
		task = result;
		taskFailure = '';
		if (before && isLifecycleTaskActive(before) && !isLifecycleTaskActive(result)) onCreated();
		if (result.status === 'success' && (!before || isLifecycleTaskActive(before))) {
			toast.success(`${accepted.name} created`, { position: 'bottom-center' });
		}
	}

	async function create() {
		attempted = true;
		if (saving || !ready) return;
		if (!valid) {
			const first = STEPS.find((entry) => hasStepProblems(entry.id, issues));
			if (first) step = first.id;
			return;
		}
		saving = true;
		saveError = '';
		const request = createRequest(draft, host);
		try {
			const check = await validateNewJail(request, host);
			if (lifetime.signal.aborted) return;
			const response = check.status === 'success' ? await newJail(request, host) : check;
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				const parsed = JailCreationAcceptedSchema.safeParse(response.data);
				if (parsed.success) {
					accepted = {
						taskId: parsed.data.taskId,
						ctId: parsed.data.ctId,
						name: parsed.data.name
					};
					task = null;
					onCreated();
					void followTask();
					return;
				}
				toast.success(`${request.name} is being created`, { position: 'bottom-center' });
				onCreated();
				onClose();
				return;
			}
			const detail = createError(response);
			if (detail.field) {
				serverErrors[detail.field] = { message: detail.message, value: fieldValue(detail.field) };
				step = FIELD_STEP[detail.field];
			} else {
				saveError = detail.message;
			}
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			saveError = 'The jail couldn’t be created.';
		} finally {
			if (!lifetime.signal.aborted) saving = false;
		}
	}

	function backToSettings() {
		accepted = null;
		task = null;
		taskFailure = '';
	}

	function closeDialog() {
		if (accepted && task && isLifecycleTaskActive(task)) {
			toast.info(`${accepted.name} keeps being created in the background`, {
				position: 'bottom-center'
			});
		}
		onClose();
	}

	function reviewNetwork(): string {
		if (draft.network === NONE) return 'None yet';
		if (draft.network === INHERIT) {
			return `Host network (${[draft.inheritIPv4 ? 'IPv4' : '', draft.inheritIPv6 ? 'IPv6' : '']
				.filter(Boolean)
				.join(', ')})`;
		}
		const describe = (mode: AddressMode, value: string, auto: string, family: string) => {
			if (mode === 'off') return '';
			if (mode === 'auto') return auto;
			if (mode === 'linklocal') return `${family} Link-Local`;
			const object = objects.find((entry) => `obj:${entry.id}` === value);
			return `${family} ${object ? object.name : value}`;
		};
		return [
			draft.network,
			describe(draft.ipv4Mode, draft.ipv4, 'DHCP', 'IPv4'),
			describe(draft.ipv6Mode, draft.ipv6, 'SLAAC', 'IPv6')
		]
			.filter(Boolean)
			.join(' · ');
	}
</script>

{#snippet text(field: Field, key: keyof Draft, label: string, help: string, placeholder: string)}
	<FieldBlock id="{id}-{field}" {label} {help} error={problem(field)}>
		<Input
			id="{id}-{field}"
			value={String(draft[key])}
			{placeholder}
			autocomplete="off"
			spellcheck={false}
			disabled={saving}
			oninput={(event) => setText(key, event.currentTarget.value)}
			onblur={() => touched.add(field)}
			aria-invalid={problem(field) ? true : undefined}
			aria-describedby={described(field)}
		/>
	</FieldBlock>
{/snippet}

{#snippet segmented(
	label: string,
	options: { value: string; label: string }[],
	value: string,
	onChange: (value: string) => void
)}
	<div
		class="bg-muted inline-flex h-9 shrink-0 items-center rounded-md p-0.5"
		role="radiogroup"
		aria-label={label}
	>
		{#each options as option (option.value)}
			<button
				type="button"
				role="radio"
				aria-checked={value === option.value}
				class="h-8 rounded px-3 text-sm transition-colors {value === option.value
					? 'bg-background font-medium shadow-sm'
					: 'text-muted-foreground hover:text-foreground'}"
				disabled={saving}
				onclick={() => onChange(option.value)}
			>
				{option.label}
			</button>
		{/each}
	</div>
{/snippet}

{#snippet basics()}
	<div class="grid gap-4 sm:grid-cols-[minmax(0,1fr)_10rem]">
		{@render text('name', 'name', 'Name', 'Letters, digits, hyphens and underscores.', 'Jail Name')}
		{@render text(
			'ctId',
			'ctId',
			'ID',
			'A number from 1 to 9999. VMs and jails share these IDs, and Sylve suggests the next free one.',
			'ID'
		)}
	</div>
	{@render text(
		'hostname',
		'hostname',
		'Hostname',
		'The name the jail uses for itself. Leave it empty to use the jail’s name.',
		'Optional'
	)}
	<FieldBlock
		id="{id}-type"
		label="Type"
		help="FreeBSD jails run a FreeBSD userland. Linux jails run a Linux userland through FreeBSD’s Linux compatibility."
		labelFor={false}
	>
		{@render segmented(
			'Jail type',
			[
				{ value: 'freebsd', label: 'FreeBSD' },
				{ value: 'linux', label: 'Linux' }
			],
			draft.type,
			(value) => setType(value as Draft['type'])
		)}
	</FieldBlock>
	<FieldBlock id="{id}-description" label="Description" error={problem('description')}>
		<Textarea
			id="{id}-description"
			value={draft.description}
			placeholder="Optional"
			rows={3}
			disabled={saving}
			oninput={(event) => (draft.description = event.currentTarget.value)}
			onblur={() => touched.add('description')}
		/>
	</FieldBlock>
{/snippet}

{#snippet baseStep()}
	<FieldBlock
		id="{id}-pool"
		label="Pool"
		help="Where the jail’s files are kept."
		error={problem('pool')}
	>
		<Select.Root type="single" value={draft.pool} onValueChange={setPool} disabled={saving}>
			<Select.Trigger
				id="{id}-pool"
				class="bg-background h-9 w-full dark:hover:bg-input/30"
				aria-invalid={problem('pool') ? true : undefined}
			>
				<span class="truncate {draft.pool ? '' : 'text-muted-foreground'}">
					{draft.pool || 'Choose a Pool'}
				</span>
			</Select.Trigger>
			<Select.Content class="z-60">
				{#each context.pools as pool (pool.name)}
					<Select.Item value={pool.name} label={pool.name} disabled={Boolean(pool.blocked)}>
						{pool.name}
						<span class="text-muted-foreground ml-auto text-xs">
							{pool.blocked || `${formatBytesBinary(pool.free ?? 0, { fallback: '0 B' })} free`}
						</span>
					</Select.Item>
				{:else}
					<p class="text-muted-foreground px-2 py-1.5 text-sm">No pools on this node.</p>
				{/each}
			</Select.Content>
		</Select.Root>
	</FieldBlock>
	<FieldBlock
		id="{id}-source"
		label="Start From"
		help="A fresh base system, or the files of an existing jail root dataset on this node."
		labelFor={false}
	>
		<RadioGroup.Root
			value={draft.source}
			onValueChange={(value) => {
				draft.source = value as Draft['source'];
				if (value === 'zfs') void loadSources();
			}}
			class="grid gap-2 sm:grid-cols-2"
			disabled={saving}
		>
			{#each [{ value: 'base', label: 'A Base System', detail: 'A downloaded FreeBSD base or rootfs', blocked: '' }, { value: 'zfs', label: 'An Existing Dataset', detail: 'Reuse a jail root that’s already on this node', blocked: hostAdmin ? '' : 'You need Sys.Modify on this node' }] as option (option.value)}
				<Label
					for="{id}-source-{option.value}"
					class="flex cursor-pointer items-start gap-3 rounded-md border p-3 font-normal {option.blocked
						? 'cursor-help opacity-60'
						: ''} {draft.source === option.value ? 'border-primary' : ''}"
					title={option.blocked || undefined}
				>
					<RadioGroup.Item
						value={option.value}
						id="{id}-source-{option.value}"
						class="mt-0.5"
						disabled={Boolean(option.blocked)}
					/>
					<span class="grid gap-0.5">
						<span class="text-sm font-medium">{option.label}</span>
						<span class="text-muted-foreground text-xs">{option.blocked || option.detail}</span>
					</span>
				</Label>
			{/each}
		</RadioGroup.Root>
	</FieldBlock>

	{#if draft.source === 'base'}
		<FieldBlock
			id="{id}-base"
			label="Base"
			help="FreeBSD bases are downloaded per pool below. Linux root filesystems come from the Downloads page."
			error={problem('base')}
		>
			<Select.Root
				type="single"
				value={draft.base}
				onValueChange={(value) => (draft.base = value)}
				disabled={saving || !draft.pool}
			>
				<Select.Trigger
					id="{id}-base"
					class="bg-background h-9 w-full dark:hover:bg-input/30"
					aria-invalid={problem('base') ? true : undefined}
				>
					<span class="truncate {draft.base ? '' : 'text-muted-foreground'}">
						{context.bases.find((entry) => entry.value === draft.base)?.label ??
							(draft.pool ? 'Choose a Base' : 'Choose a pool first')}
					</span>
				</Select.Trigger>
				<Select.Content class="z-60">
					{#each context.bases as base (base.value)}
						<Select.Item value={base.value} label={base.label} disabled={Boolean(base.blocked)}>
							{base.label}
							<span class="text-muted-foreground ml-auto text-xs"
								>{base.blocked || base.detail}</span
							>
						</Select.Item>
					{:else}
						<p class="text-muted-foreground px-2 py-1.5 text-sm">
							Nothing downloaded yet. Download a base below.
						</p>
					{/each}
				</Select.Content>
			</Select.Root>
		</FieldBlock>
		{#if draft.pool && pending.length}
			<div class="space-y-2 rounded-md border p-3" aria-label="FreeBSD bases to download">
				<p class="text-muted-foreground text-xs">Download a FreeBSD base to {draft.pool}</p>
				<ul class="space-y-2">
					{#each pending as entry (entry.name)}
						{@const busy =
							entry.status === 'running' ||
							entry.status === 'pending' ||
							downloading.has(`${entry.pool}:${entry.name}`)}
						{@const phase = BOOTSTRAP_PHASES[entry.phase] ?? { label: entry.phase, percent: 50 }}
						<li class="grid gap-1.5">
							<div class="flex items-center justify-between gap-3">
								<span class="grid min-w-0">
									<span class="truncate text-sm">{entry.label}</span>
									<span
										class="truncate text-xs {entry.status === 'failed'
											? 'text-destructive'
											: 'text-muted-foreground'}"
									>
										{entry.status === 'failed'
											? entry.error || 'The download failed'
											: entry.status === 'orphaned'
												? 'Its dataset is missing. Download it again'
												: busy
													? `${entry.status === 'pending' ? 'Queued' : phase.label}…`
													: entry.type === 'minimal'
														? 'Just the essentials'
														: 'The full base system'}
									</span>
								</span>
								<Button
									type="button"
									variant="outline"
									size="sm"
									class="h-8 shrink-0 gap-1.5"
									disabled={busy || saving || !allowed('Sys.Modify', nodePath(host))}
									title={allowed('Sys.Modify', nodePath(host))
										? undefined
										: 'You need Sys.Modify on this node'}
									onclick={() => void download(entry)}
								>
									<span
										class="{busy
											? 'icon-[lucide--loader-circle] animate-spin'
											: 'icon-[lucide--download]'} size-3.5"
										aria-hidden="true"
									></span>
									{busy ? 'Downloading' : entry.status === 'failed' ? 'Try Again' : 'Download'}
								</Button>
							</div>
							{#if busy}
								<Progress
									value={entry.status === 'pending' ? 0 : phase.percent}
									max={100}
									class="h-1.5"
								/>
							{/if}
						</li>
					{/each}
				</ul>
			</div>
		{/if}
	{:else}
		<FieldBlock
			id="{id}-dataset"
			label="Dataset"
			help="Jail roots on this node that no jail uses. Registered jails and Sylve’s own datasets aren’t listed."
			error={problem('dataset')}
		>
			<Select.Root
				type="single"
				value={draft.dataset}
				onValueChange={(value) => {
					draft.dataset = value;
					draft.guid = sources?.find((entry) => entry.name === value)?.guid ?? '';
				}}
				disabled={saving || sources === null}
			>
				<Select.Trigger
					id="{id}-dataset"
					class="bg-background h-9 w-full dark:hover:bg-input/30"
					aria-invalid={problem('dataset') ? true : undefined}
				>
					<span
						class="truncate font-mono text-sm {draft.dataset
							? ''
							: 'text-muted-foreground font-sans'}"
					>
						{draft.dataset || (sources === null ? 'Loading…' : 'Choose a Dataset')}
					</span>
				</Select.Trigger>
				<Select.Content class="z-60">
					{#each sources ?? [] as dataset (dataset.name)}
						<Select.Item value={dataset.name} label={dataset.name}>
							<span class="font-mono text-sm">{dataset.name}</span>
							<span class="text-muted-foreground ml-auto text-xs">
								{formatBytesBinary(dataset.referenced, { fallback: '0 B' })}
							</span>
						</Select.Item>
					{:else}
						<p class="text-muted-foreground px-2 py-1.5 text-sm">
							No unused jail roots on this node.
						</p>
					{/each}
				</Select.Content>
			</Select.Root>
		</FieldBlock>
		<FieldBlock
			id="{id}-rename"
			label="How to Use It"
			help="Moving renames the dataset into place, which is instant but needs the same pool. Copying leaves the original alone."
			labelFor={false}
		>
			{@render segmented(
				'Move or copy',
				[
					{ value: 'move', label: 'Move It' },
					{ value: 'copy', label: 'Copy It' }
				],
				draft.rename ? 'move' : 'copy',
				(value) => (draft.rename = value === 'move')
			)}
		</FieldBlock>
		{#if draft.dataset && draft.pool && poolOf(draft.dataset) !== draft.pool && !draft.rename}
			{@const size = sources?.find((entry) => entry.name === draft.dataset)?.referenced ?? 0}
			<p class="text-muted-foreground text-xs">
				The copy needs about {formatBytesBinary(size, { fallback: '0 B' })} on {draft.pool}.
			</p>
		{/if}
	{/if}
{/snippet}

{#snippet address(family: 4 | 6)}
	{@const mode = family === 4 ? draft.ipv4Mode : draft.ipv6Mode}
	{@const field = (family === 4 ? 'ipv4' : 'ipv6') as Field}
	{@const gateway = (family === 4 ? 'ipv4Gateway' : 'ipv6Gateway') as Field}
	<div class="space-y-3 rounded-md border p-3">
		<div class="flex flex-wrap items-center justify-between gap-2">
			<span class="text-sm font-medium">IPv{family}</span>
			{@render segmented(
				`IPv${family}`,
				ADDRESS_MODES[family].filter((option) => draft.type === 'freebsd' || option.linux),
				mode,
				(value) => {
					if (family === 4) draft.ipv4Mode = value as AddressMode;
					else draft.ipv6Mode = value as AddressMode;
				}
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
						options={objectOptions(objects, field)}
						placeholder="Choose or Type an Address"
						search="Search or type an address…"
						empty="No unused networks. Type an address."
						custom={typedAddress(family, true)}
						disabled={saving}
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
						options={objectOptions(objects, gateway)}
						placeholder="Optional"
						search="Search or type an address…"
						empty="No hosts. Type an address."
						custom={typedAddress(family, false)}
						disabled={saving}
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

{#snippet networkStep()}
	<FieldBlock
		id="{id}-network"
		label="Connect To"
		help="A switch gives the jail its own network interface. The host network shares the node’s addresses. You can also add a network later."
		error={problem('network')}
	>
		<Select.Root type="single" value={draft.network} onValueChange={setNetwork} disabled={saving}>
			<Select.Trigger
				id="{id}-network"
				class="bg-background h-9 w-full dark:hover:bg-input/30"
				aria-invalid={problem('network') ? true : undefined}
			>
				<span class="truncate">
					{draft.network === NONE
						? 'No Network Yet'
						: draft.network === INHERIT
							? 'Host Network'
							: draft.network}
				</span>
			</Select.Trigger>
			<Select.Content class="z-60">
				<Select.Item value={NONE} label="No Network Yet">
					No Network Yet
					<span class="text-muted-foreground ml-auto text-xs">Add one later</span>
				</Select.Item>
				<Select.Item value={INHERIT} label="Host Network" disabled={!hostAdmin}>
					Host Network
					<span class="text-muted-foreground ml-auto text-xs">
						{hostAdmin ? 'Share the node’s addresses' : 'Needs Sys.Modify on this node'}
					</span>
				</Select.Item>
				{#each context.switches as choice (choice.value)}
					<Select.Item value={choice.value} label={choice.label} disabled={Boolean(choice.blocked)}>
						{choice.label}
						<span class="text-muted-foreground ml-auto text-xs"
							>{choice.blocked || choice.detail}</span
						>
					</Select.Item>
				{/each}
			</Select.Content>
		</Select.Root>
	</FieldBlock>

	{#if draft.network === INHERIT}
		<FieldBlock id="{id}-inherit" label="Share" error={problem('inherit')} labelFor={false}>
			<div class="grid gap-2 sm:grid-cols-2">
				<Toggle
					id="{id}-inherit4"
					label="IPv4"
					help="The jail uses the node’s IPv4 addresses."
					checked={draft.inheritIPv4}
					disabled={saving}
					onChange={(value) => (draft.inheritIPv4 = value)}
				/>
				<Toggle
					id="{id}-inherit6"
					label="IPv6"
					help="The jail uses the node’s IPv6 addresses."
					checked={draft.inheritIPv6}
					disabled={saving}
					onChange={(value) => (draft.inheritIPv6 = value)}
				/>
			</div>
		</FieldBlock>
	{:else if onSwitch}
		{@render address(4)}
		{@render address(6)}
		<FieldBlock
			id="{id}-mac"
			label="MAC Address"
			help="Leave it to Sylve, pick an unused MAC object, or type one. A typed MAC becomes a new object."
			error={problem('mac')}
		>
			<Picker
				id="{id}-mac"
				value={draft.mac}
				options={[{ value: '', label: 'Generate Automatically' }, ...objectOptions(objects, 'mac')]}
				placeholder="Generate Automatically"
				search="Search or type a MAC…"
				empty="No unused MAC objects. Type a MAC."
				custom={(typed) => (isValidMACAddress(typed) ? typed : '')}
				disabled={saving}
				invalid={Boolean(problem('mac'))}
				describedBy={described('mac')}
				onChange={(value) => {
					draft.mac = value;
					touched.add('mac');
				}}
			/>
		</FieldBlock>
		{#if chosenSwitch?.vlanFiltering}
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
						(value) => (draft.vlanMode = value as Draft['vlanMode'])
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

	<Toggle
		id="{id}-dns"
		label="Set DNS Servers"
		help="Writes the jail’s /etc/resolv.conf. Leave it off to keep whatever the base system has."
		checked={draft.dns}
		disabled={saving}
		onChange={(value) => (draft.dns = value)}
	/>
	{#if draft.dns}
		<div class="space-y-2">
			<Select.Root
				type="single"
				value={dnsPreset}
				onValueChange={(value) => {
					dnsPreset = value;
					if (DNS_PRESETS[value]) draft.resolvConf = DNS_PRESETS[value].text;
				}}
				disabled={saving}
			>
				<Select.Trigger
					class="bg-background h-9 w-full dark:hover:bg-input/30"
					aria-label="DNS preset"
				>
					<span class="truncate {dnsPreset ? '' : 'text-muted-foreground'}">
						{DNS_PRESETS[dnsPreset]?.label ?? 'Fill In From a Preset'}
					</span>
				</Select.Trigger>
				<Select.Content class="z-60">
					{#each Object.entries(DNS_PRESETS) as [key, preset] (key)}
						<Select.Item value={key} label={preset.label} />
					{/each}
				</Select.Content>
			</Select.Root>
			<Textarea
				value={draft.resolvConf}
				placeholder="resolv.conf"
				rows={4}
				class="font-mono text-xs"
				disabled={saving}
				aria-label="resolv.conf"
				oninput={(event) => {
					draft.resolvConf = event.currentTarget.value;
					dnsPreset = '';
				}}
			/>
		</div>
	{/if}
{/snippet}

{#snippet resourcesStep()}
	<Toggle
		id="{id}-limits"
		label="Limit CPU and Memory"
		help="Caps the cores and memory the jail can use. Without limits it can use the whole node."
		checked={draft.limits}
		disabled={saving}
		onChange={(value) => (draft.limits = value)}
	/>
	{#if draft.limits}
		<div class="grid gap-4 sm:grid-cols-2">
			{@render text(
				'cores',
				'cores',
				'CPU Cores',
				logicalCores
					? `This node has ${logicalCores} logical cores.`
					: 'How many cores it may use.',
				'Cores'
			)}
			<FieldBlock
				id="{id}-memory"
				label="Memory"
				help="A size like 2 GiB or 512 MiB."
				error={problem('memory')}
			>
				<Input
					id="{id}-memory"
					value={draft.memory}
					placeholder="Memory"
					autocomplete="off"
					disabled={saving}
					oninput={(event) => (draft.memory = event.currentTarget.value)}
					onblur={() => {
						touched.add('memory');
						const bytes = parseSizeInputToBytes(draft.memory);
						if (bytes) draft.memory = exactSize(bytes);
					}}
					aria-invalid={problem('memory') ? true : undefined}
					aria-describedby={described('memory')}
				/>
			</FieldBlock>
		</div>
	{/if}
	<FieldBlock
		id="{id}-bootOrder"
		label="Boot Order"
		help="Lower numbers start first, together with VMs."
		error={problem('bootOrder')}
	>
		<Input
			id="{id}-bootOrder"
			value={draft.bootOrder}
			placeholder="Order"
			autocomplete="off"
			spellcheck={false}
			disabled={saving || !draft.startAtBoot}
			title={draft.startAtBoot ? undefined : 'Turn on Start at Boot first'}
			oninput={(event) => (draft.bootOrder = event.currentTarget.value)}
			onblur={() => touched.add('bootOrder')}
			aria-invalid={problem('bootOrder') ? true : undefined}
			aria-describedby={described('bootOrder')}
		/>
	</FieldBlock>
	<div class="grid gap-4 sm:grid-cols-2">
		<Toggle
			id="{id}-boot"
			label="Start at Boot"
			help="Start the jail when the node starts."
			checked={draft.startAtBoot}
			disabled={saving}
			onChange={(value) => (draft.startAtBoot = value)}
		/>
		<Toggle
			id="{id}-devfs"
			label="Custom devfs Ruleset"
			help="Device rules that replace the default ones, written in devfs.rules syntax."
			checked={draft.customDevfs}
			disabled={saving}
			blocked={devfsDisabled ? 'devfs rulesets are turned off on this node' : ''}
			onChange={(value) => (draft.customDevfs = value)}
		/>
	</div>
	{#if draft.customDevfs && !devfsDisabled}
		<Textarea
			value={draft.devfsRuleset}
			placeholder="Rules"
			rows={4}
			class="font-mono text-xs"
			disabled={saving}
			aria-label="devfs ruleset"
			oninput={(event) => (draft.devfsRuleset = event.currentTarget.value)}
		/>
	{/if}
{/snippet}

{#snippet advancedStep()}
	<FieldBlock
		id="{id}-allowed"
		label="Allowed Actions"
		help="Things the jail’s root user may do that jails can’t by default."
		labelFor={false}
	>
		<div
			class="grid max-h-56 gap-x-4 gap-y-1.5 overflow-y-auto rounded-md border p-3 sm:grid-cols-2"
		>
			{#each allowedChoices as option (option.value)}
				<div class="flex min-w-0 items-start gap-2">
					<Checkbox
						id="{id}-allow-{option.value}"
						class="mt-0.5"
						checked={draft.allowed.includes(option.value)}
						disabled={saving}
						onCheckedChange={(value) =>
							(draft.allowed =
								value === true
									? [...draft.allowed, option.value]
									: draft.allowed.filter((entry) => entry !== option.value))}
					/>
					<Label for="{id}-allow-{option.value}" class="grid min-w-0 gap-0 font-normal">
						<span class="truncate text-sm">{option.label}</span>
						<span class="text-muted-foreground truncate font-mono text-xs">{option.value}</span>
					</Label>
				</div>
			{/each}
		</div>
	</FieldBlock>
	<Toggle
		id="{id}-clean"
		label="Clean Environment"
		help="Start the jail’s commands with an empty environment instead of the host’s."
		checked={draft.cleanEnvironment}
		disabled={saving}
		onChange={(value) => (draft.cleanEnvironment = value)}
	/>
	<FieldBlock
		id="{id}-fstab"
		label="Extra Mounts"
		help={jailRoot
			? `fstab lines the host mounts when the jail starts, so mount points are host paths inside the jail’s root, ${jailRoot}. Linux jails usually need their own /dev, /proc and /sys mounts.`
			: 'fstab lines the host mounts when the jail starts, so mount points are host paths inside the jail’s root. Linux jails usually need their own /dev, /proc and /sys mounts.'}
		error={problem('fstab')}
	>
		{#snippet extra()}
			{#if draft.type === 'linux'}
				<Button
					type="button"
					variant="outline"
					size="sm"
					class="h-7 gap-1.5 text-xs"
					disabled={saving || !jailRoot}
					title={jailRoot ? undefined : 'Choose a pool and an ID first'}
					onclick={() => jailRoot && (draft.fstab = generateSimpleLinuxFSTab(jailRoot))}
				>
					<span class="icon-[lucide--wand-sparkles] size-3.5" aria-hidden="true"></span>Add Linux
					Mounts
				</Button>
			{/if}
		{/snippet}
		<Textarea
			id="{id}-fstab"
			value={draft.fstab}
			placeholder={jailRoot ? `proc  ${jailRoot}/proc  procfs  rw  0  0` : 'Optional'}
			rows={4}
			class="font-mono text-xs"
			disabled={saving}
			oninput={(event) => (draft.fstab = event.currentTarget.value)}
		/>
	</FieldBlock>
	<FieldBlock
		id="{id}-options"
		label="Extra Jail Settings"
		help="Lines added as they are to the jail’s jail.conf block."
	>
		<Textarea
			id="{id}-options"
			value={draft.additionalOptions}
			placeholder="Optional"
			rows={3}
			class="font-mono text-xs"
			disabled={saving}
			oninput={(event) => (draft.additionalOptions = event.currentTarget.value)}
		/>
	</FieldBlock>
	<div class="grid gap-4 sm:grid-cols-2">
		<FieldBlock
			id="{id}-meta"
			label="Metadata"
			help="KEY=VALUE lines stored with the jail and readable from inside it."
			error={problem('meta')}
		>
			<Textarea
				id="{id}-meta"
				value={draft.meta}
				placeholder="Optional"
				rows={3}
				class="font-mono text-xs"
				disabled={saving}
				oninput={(event) => (draft.meta = event.currentTarget.value)}
				onblur={() => touched.add('meta')}
			/>
		</FieldBlock>
		<FieldBlock
			id="{id}-env"
			label="Environment"
			help="KEY=VALUE lines set as environment variables inside the jail."
			error={problem('env')}
		>
			<Textarea
				id="{id}-env"
				value={draft.env}
				placeholder="Optional"
				rows={3}
				class="font-mono text-xs"
				disabled={saving}
				oninput={(event) => (draft.env = event.currentTarget.value)}
				onblur={() => touched.add('env')}
			/>
		</FieldBlock>
	</div>
	<FieldBlock
		id="{id}-hooks"
		label="Hooks"
		help="Scripts that run as the jail starts and stops. Pre and post hooks run on the host; start and stop run inside the jail."
		error={problem('hooks')}
		labelFor={false}
	>
		<ul class="space-y-2">
			{#each ExecPhaseDefs as phase (phase.key)}
				{@const hook = draft.hooks[phase.key]}
				<li class="space-y-2">
					<Toggle
						id="{id}-hook-{phase.key}"
						label={phase.label.replace(/\s*\(.*\)$/, '')}
						help={phase.description}
						checked={hook.enabled}
						disabled={saving}
						onChange={(value) => (draft.hooks[phase.key].enabled = value)}
					/>
					{#if hook.enabled}
						<Textarea
							value={hook.script}
							placeholder="Script"
							rows={2}
							class="font-mono text-xs"
							disabled={saving}
							aria-label="{phase.label} script"
							aria-invalid={problem('hooks') && !hook.script.trim() ? true : undefined}
							oninput={(event) => (draft.hooks[phase.key].script = event.currentTarget.value)}
						/>
					{/if}
				</li>
			{/each}
		</ul>
	</FieldBlock>
{/snippet}

{#snippet fact(label: string, value: string, target: Step)}
	<div class="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-0.5">
		<dt class="text-muted-foreground flex items-center gap-1.5 text-xs">
			{label}
			{#if hasStepProblems(target, issues) && attempted}
				<span class="icon-[lucide--alert-circle] text-destructive size-3" aria-hidden="true"></span>
			{/if}
		</dt>
		<dd class="text-sm break-words">{value || '—'}</dd>
	</div>
{/snippet}

{#snippet reviewStep()}
	{@const base =
		draft.source === 'zfs'
			? `${draft.rename ? 'Move' : 'Copy'} ${draft.dataset || '—'}`
			: (context.bases.find((entry) => entry.value === draft.base)?.label ?? '')}
	<dl class="grid gap-3 rounded-md border px-3 py-2.5 sm:grid-cols-2">
		{@render fact(
			'Name',
			[draft.name.trim(), draft.ctId.trim()].filter(Boolean).join(' · '),
			'basics'
		)}
		{@render fact('Type', TYPES[draft.type], 'basics')}
		{@render fact('Hostname', draft.hostname || draft.name, 'basics')}
		{@render fact('Base', base, 'base')}
		{@render fact('Pool', draft.pool, 'base')}
		{@render fact('Network', reviewNetwork(), 'network')}
		{@render fact(
			'Resources',
			draft.limits
				? `${draft.cores} ${draft.cores === '1' ? 'core' : 'cores'} · ${draft.memory}`
				: 'No limits',
			'resources'
		)}
		{@render fact(
			'Start at Boot',
			draft.startAtBoot ? `Yes · order ${draft.bootOrder}` : 'No',
			'resources'
		)}
		{@render fact(
			'Allowed Actions',
			draft.allowed.length ? `${draft.allowed.length} allowed` : 'None',
			'advanced'
		)}
		{@render fact(
			'Hooks',
			Object.values(draft.hooks).filter((hook) => hook.enabled).length
				? `${Object.values(draft.hooks).filter((hook) => hook.enabled).length} set`
				: 'None',
			'advanced'
		)}
	</dl>
	{#if attempted && !valid}
		<p class="text-destructive text-sm" role="alert">Fix the steps marked in red first.</p>
	{/if}
{/snippet}

{#snippet progressView()}
	{@const current = task ? phaseOf(task.message) : 0}
	{@const failed = task?.status === 'failed'}
	{@const done = task?.status === 'success'}
	<div class="space-y-4 p-4">
		<p class="text-sm">
			{#if done}
				<span class="font-medium">{accepted?.name}</span> is ready.
			{:else if failed}
				<span class="font-medium">{accepted?.name}</span> couldn’t be created.
			{:else}
				Creating <span class="font-medium">{accepted?.name}</span>. You can close this; it keeps
				going in the background.
			{/if}
		</p>
		<ol class="space-y-2" aria-label="Creation steps">
			{#each PHASES as phase, position (phase)}
				{@const state =
					done || position < current
						? 'done'
						: position === current
							? failed
								? 'failed'
								: 'active'
							: 'waiting'}
				<li class="flex items-center gap-2.5 text-sm">
					<span
						class="flex size-5 shrink-0 items-center justify-center rounded-full border text-xs {state ===
						'done'
							? 'border-emerald-500 bg-emerald-500 text-white'
							: state === 'active'
								? 'border-primary text-primary'
								: state === 'failed'
									? 'border-destructive text-destructive'
									: 'text-muted-foreground'}"
						aria-hidden="true"
					>
						{#if state === 'done'}
							<span class="icon-[lucide--check] size-3"></span>
						{:else if state === 'active'}
							<span class="icon-[lucide--loader-circle] size-3 animate-spin"></span>
						{:else if state === 'failed'}
							<span class="icon-[lucide--x] size-3"></span>
						{:else}
							{position + 1}
						{/if}
					</span>
					<span class={state === 'waiting' ? 'text-muted-foreground' : ''}>{phase}</span>
					<span class="sr-only">({state})</span>
				</li>
			{/each}
		</ol>
		{#if failed}
			<div
				class="space-y-2 rounded-md border border-red-500/30 bg-red-500/5 px-3 py-2.5"
				role="alert"
			>
				<p class="text-destructive text-sm font-medium">
					{createError({ message: '', error: task?.error ?? '' }).message}
				</p>
				{#if task?.error}
					<details class="text-muted-foreground text-xs">
						<summary class="cursor-pointer select-none">Technical Details</summary>
						<p class="mt-1 font-mono break-all">{task.error}</p>
					</details>
				{/if}
			</div>
		{/if}
		{#if taskFailure}
			<p class="text-muted-foreground text-xs" role="status">{taskFailure}</p>
		{/if}
	</div>
{/snippet}

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open && !saving) closeDialog();
	}}
>
	<Dialog.Content
		class="flex flex-col gap-0 overflow-hidden p-0 {accepted
			? 'max-h-[calc(100dvh-2rem)] sm:max-w-lg'
			: 'h-[min(46rem,calc(100dvh-2rem))] sm:max-w-4xl'}"
		showCloseButton={false}
		escapeKeydownBehavior={saving ? 'ignore' : 'close'}
		interactOutsideBehavior="ignore"
		aria-busy={saving}
	>
		<form class="flex min-h-0 flex-1 flex-col" onsubmit={onSubmit} novalidate>
			<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
				<Dialog.Header class="min-w-0 text-left">
					<Dialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
						<span
							class="icon-[hugeicons--prison] text-zen-highlight-foreground size-5 shrink-0"
							aria-hidden="true"
						></span>
						New Jail
					</Dialog.Title>
					<Dialog.Description class="sr-only">Create a jail on {host}.</Dialog.Description>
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
			{#if accepted}
				<ScrollArea
					class="flex min-h-0 flex-1 flex-col"
					fade
					scrollbarYClasses="hidden"
					viewportProps={{ class: 'min-h-0 flex-1 overscroll-contain' }}
				>
					{@render progressView()}
				</ScrollArea>
				<div class="flex shrink-0 items-center justify-end gap-2 border-t p-4">
					{#if task?.status === 'failed'}
						<Button type="button" variant="outline" class="h-9" onclick={backToSettings}>
							Back to Settings
						</Button>
					{/if}
					{#if task?.status === 'success'}
						<Button type="button" variant="outline" class="h-9" onclick={closeDialog}>Close</Button>
						<Button
							type="button"
							class="h-9"
							href="/{host}/jail/{accepted.ctId}/summary"
							onclick={() => onClose()}
						>
							Open Jail
						</Button>
					{:else}
						<Button type="button" class="h-9" onclick={closeDialog}>Close</Button>
					{/if}
				</div>
			{:else}
				<div class="flex min-h-0 flex-1 flex-col md:flex-row">
					<nav
						class="flex shrink-0 gap-1 overflow-x-auto border-b p-2 md:w-52 md:flex-col md:overflow-visible md:border-r md:border-b-0"
						aria-label="Steps"
					>
						{#each STEPS as entry, position (entry.id)}
							{@const flagged = stepFlagged(entry.id)}
							<button
								type="button"
								class="focus-visible:ring-ring flex shrink-0 items-center gap-2.5 rounded-md px-2.5 py-2 text-left text-sm focus-visible:ring-2 focus-visible:outline-none {entry.id ===
								step
									? 'bg-muted text-foreground font-medium'
									: 'text-muted-foreground hover:bg-muted/50 hover:text-foreground'}"
								aria-current={entry.id === step ? 'step' : undefined}
								onclick={() => (step = entry.id)}
							>
								<span
									class="flex size-6 shrink-0 items-center justify-center rounded-full border text-xs tabular-nums {flagged
										? 'border-destructive text-destructive'
										: entry.id === step
											? 'border-primary text-primary'
											: ''}"
									aria-hidden="true"
								>
									{#if flagged}
										<span class="icon-[lucide--alert-circle] size-3.5"></span>
									{:else}
										{position + 1}
									{/if}
								</span>
								<span class="truncate">{entry.label}</span>
								{#if flagged}
									<span class="sr-only">(needs attention)</span>
								{/if}
							</button>
						{/each}
					</nav>
					<ScrollArea
						class="flex min-h-0 flex-1 flex-col"
						fade
						scrollbarYClasses="hidden"
						viewportProps={{
							class: 'min-h-0 flex-1 overscroll-contain',
							role: 'region',
							'aria-label': STEPS[index]?.label ?? 'Jail settings',
							tabindex: 0
						}}
					>
						{#if !ready}
							<div
								class="text-muted-foreground flex h-64 items-center justify-center gap-2 text-sm"
								role="status"
							>
								<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
								></span>
								Loading this node’s settings…
							</div>
						{:else}
							<div class="space-y-4 p-4">
								{#if step === 'basics'}
									{@render basics()}
								{:else if step === 'base'}
									{@render baseStep()}
								{:else if step === 'network'}
									{@render networkStep()}
								{:else if step === 'resources'}
									{@render resourcesStep()}
								{:else if step === 'advanced'}
									{@render advancedStep()}
								{:else}
									{@render reviewStep()}
								{/if}
							</div>
						{/if}
					</ScrollArea>
				</div>
				{#if saveError}
					<p class="text-destructive shrink-0 border-t px-4 py-3 text-sm break-words" role="alert">
						{saveError}
					</p>
				{/if}
				<div class="flex shrink-0 items-center justify-between gap-3 border-t p-4">
					<Button
						type="button"
						variant="outline"
						class="h-9"
						disabled={saving || index === 0}
						onclick={() => go(-1)}
					>
						Back
					</Button>
					<div class="flex items-center gap-2">
						{#if !last}
							<Button type="submit" variant="outline" class="h-9" disabled={saving}>Next</Button>
						{/if}
						<Button
							type="button"
							class="h-9 gap-2"
							disabled={saving || !ready || (attempted && !valid)}
							onclick={() => void create()}
						>
							{#if saving}
								<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
								></span>
								Creating…
							{:else}
								Create Jail
							{/if}
						</Button>
					</div>
				</div>
			{/if}
		</form>
	</Dialog.Content>
</Dialog.Root>
