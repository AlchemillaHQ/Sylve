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
	import { getNetworkObjects } from '$lib/api/network/object';
	import { getSwitches } from '$lib/api/network/switch';
	import { getPCIDevices, getPPTDevices } from '$lib/api/system/pci';
	import { getBasicSettings } from '$lib/api/system/settings';
	import { getTemplates } from '$lib/api/utilities/cloud-init';
	import { getDownloadsResult } from '$lib/api/utilities/downloader';
	import { createVM } from '$lib/api/vm/vm';
	import { getPoolsResult } from '$lib/api/zfs/pool';
	import CPUSelector from '$lib/components/custom/VM/Extra/CPUSelector.svelte';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import * as RadioGroup from '$lib/components/ui/radio-group/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import { allowed, hostDetail, nodePath } from '$lib/stores/permissions.svelte';
	import type { BasicInfo } from '$lib/types/info/basic';
	import type { NetworkObject } from '$lib/types/network/object';
	import { isSwitchList, type SwitchList } from '$lib/types/network/switch';
	import type { CloudInitTemplate } from '$lib/types/utilities/cloud-init';
	import type { Download } from '$lib/types/utilities/downloader';
	import type { VM } from '$lib/types/vm/vm';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { asResult, isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { generatePassword } from '$lib/utils/string';
	import { buildPassablePCI, getPCIDeviceId, type PassablePCIDevice } from '$lib/utils/system/pci';
	import { freeVNCPort, resolutions } from '$lib/utils/vm/vnc';
	import { onDestroy, onMount, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import { vmCode } from '../vms';
	import {
		bootRomChoices,
		createError,
		createRequest,
		defaultBootRom,
		FIELD_KEYS,
		FIELD_STEP,
		hasStepProblems,
		initialDraft,
		macChoices,
		mediaChoices,
		problems,
		STEPS,
		switchChoices,
		vcpuCount,
		type Choice,
		type Context,
		type DiskType,
		type Draft,
		type Field,
		type Step,
		type TextKey
	} from './create';
	import FieldBlock from './Field.svelte';
	import Toggle from './Toggle.svelte';
	import { typing } from '../../typing.svelte';

	let {
		hostname,
		vms,
		onClose,
		onCreated
	}: { hostname: string; vms: VM[]; onClose: () => void; onCreated: () => void } = $props();

	const id = $props.id();
	const lifetime = new AbortController();
	const others = untrack(() => vms);
	const host = untrack(() => hostname);
	const hostAdmin = allowed('Sys.Modify', nodePath(host));

	let ready = $state(false);
	let info = $state.raw<BasicInfo | null>(null);
	let poolNames = $state.raw<string[]>([]);
	let poolFree = $state.raw(new Map<string, number>());
	let downloads = $state.raw<Download[]>([]);
	let switches = $state.raw<SwitchList | null>(null);
	let objects = $state.raw<NetworkObject[]>([]);
	let passable = $state.raw<PassablePCIDevice[]>([]);
	let templates = $state.raw<CloudInitTemplate[]>([]);

	let draft = $state<Draft>(initialDraft(others, undefined));
	const autoVNCPort = String(freeVNCPort(others));
	let step = $state<Step>('basics');
	const touched = new SvelteSet<Field>();
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let serverErrors = $state<Partial<Record<Field, { message: string; value: string }>>>({});
	let pinningOpen = $state(false);
	let chosenTemplate = $state('');

	let architecture = $derived(info?.architecture);
	let context = $derived<Context>({
		vms: others,
		maxVCPUs: info?.maxVCPUs ?? 0,
		pools: poolNames.map((name) => ({
			name,
			free: poolFree.get(name) ?? null,
			blocked: allowed('Datastore.AllocateSpace', `/storage/${name}`)
				? ''
				: 'You can’t use space on this pool'
		})),
		media: mediaChoices(downloads, draft.cloudInit),
		cloudImages: new Set(
			downloads.filter((entry) => entry.uType === 'cloud-init').map((entry) => entry.uuid)
		),
		switches: switchChoices(switches, (name) => allowed('Network.Use', `/switch/${name}`))
	});
	let issues = $derived(problems(draft, context));
	let valid = $derived(Object.values(issues).every((issue) => !issue));
	let vcpus = $derived(vcpuCount(draft));
	let macs = $derived(macChoices(objects));
	let index = $derived(STEPS.findIndex((entry) => entry.id === step));
	let last = $derived(index === STEPS.length - 1);

	onDestroy(() => lifetime.abort());

	onMount(async () => {
		const signal = lifetime.signal;
		const [basic, settings, media, switchList, networkObjects, pools, cloud, pci, ppt, next] =
			await Promise.all([
				asResult(getBasicInfoResult({ hostname: host, signal })),
				asResult(getBasicSettings(host)),
				asResult(getDownloadsResult({ hostname: host, signal })),
				asResult(getSwitches(host, signal)),
				hostDetail(host, () => asResult(getNetworkObjects(host)), []),
				hostDetail(host, () => asResult(getPoolsResult(false, { hostname: host, signal })), []),
				asResult(getTemplates({ hostname: host, signal })),
				hostAdmin ? hostDetail(host, () => asResult(getPCIDevices(host)), []) : [],
				hostAdmin ? hostDetail(host, () => asResult(getPPTDevices(host)), []) : [],
				getNextGuestID()
			]).catch((error) => {
				if (!isRequestCancellation(error)) throw error;
				return [];
			});
		if (signal.aborted || basic === undefined) return;
		info = isAPIResponse(basic) ? null : basic;
		poolNames = !settings || isAPIResponse(settings) ? [] : settings.pools;
		poolFree = new Map(Array.isArray(pools) ? pools.map((pool) => [pool.name, pool.free]) : []);
		downloads = Array.isArray(media) ? media : [];
		switches = switchList && isSwitchList(switchList) ? switchList : null;
		objects = Array.isArray(networkObjects) ? networkObjects : [];
		templates = Array.isArray(cloud) ? cloud : [];
		passable = Array.isArray(pci) && Array.isArray(ppt) ? buildPassablePCI(pci, ppt) : [];
		draft.rid = typeof next === 'number' && next > 0 ? String(next) : '';
		draft.bootRom = defaultBootRom(info?.architecture);
		const usable = context.pools.filter((pool) => !pool.blocked);
		if (usable.length === 1) draft.pool = usable[0].name;
		ready = true;
	});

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
		const request = createRequest(draft, autoVNCPort);
		try {
			const response = await createVM(request, { hostname: host, signal: lifetime.signal });
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				toast.success(`${request.name} created`, { position: 'bottom-center' });
				onCreated();
				onClose();
				return;
			}
			const detail = createError(vmCode(response));
			if (detail.field) {
				serverErrors[detail.field] = { message: detail.message, value: fieldValue(detail.field) };
				step = FIELD_STEP[detail.field];
			} else {
				saveError = detail.message;
			}
		} catch (error) {
			if (lifetime.signal.aborted || isRequestCancellation(error)) return;
			saveError = 'The VM couldn’t be created.';
		} finally {
			if (!lifetime.signal.aborted) saving = false;
		}
	}

	function applyTemplate(value: string) {
		const template = templates.find((entry) => String(entry.id) === value);
		if (!template) return;
		chosenTemplate = value;
		draft.cloudInitData = template.user;
		draft.cloudInitMeta = template.meta;
		draft.cloudInitNetwork = template.networkConfig;
	}

	const DISKS: { value: DiskType; label: string; description: string }[] = [
		{ value: 'zvol', label: 'ZFS Volume', description: 'A block device on a pool' },
		{ value: 'raw', label: 'Raw Image', description: 'A disk image file on a pool' },
		{ value: 'none', label: 'No Disk', description: 'Add disks later' }
	];
	const DISK_EMULATION = [
		{ value: 'nvme', label: 'NVMe' },
		{ value: 'virtio-blk', label: 'VirtIO' },
		{ value: 'ahci-hd', label: 'AHCI (SATA)' }
	];
	const CPU_FIELDS = [
		['sockets', 'Sockets'],
		['cores', 'Cores'],
		['threads', 'Threads']
	] as const;
	const NIC_EMULATION = [
		{ value: 'e1000', label: 'Intel E1000' },
		{ value: 'virtio', label: 'VirtIO' }
	];
</script>

{#snippet cards(
	key: string,
	value: string,
	options: { value: string; label: string; description: string }[],
	onChange: (value: string) => void
)}
	<RadioGroup.Root
		{value}
		onValueChange={onChange}
		disabled={saving}
		class="grid gap-2 {options.length === 3 ? 'sm:grid-cols-3' : 'sm:grid-cols-2'}"
		aria-labelledby="{id}-{key}-heading"
	>
		{#each options as option (option.value)}
			<label
				for="{id}-{key}-{option.value}"
				class="has-[[data-state=checked]]:border-primary has-[[data-state=checked]]:bg-muted/40 flex min-w-0 cursor-pointer flex-col gap-1 rounded-lg border p-2.5 has-[:disabled]:cursor-not-allowed has-[:disabled]:opacity-70"
			>
				<span class="flex items-center justify-between gap-2">
					<span class="text-sm leading-tight font-medium">{option.label}</span>
					<RadioGroup.Item value={option.value} id="{id}-{key}-{option.value}" />
				</span>
				<span class="text-muted-foreground truncate text-xs leading-snug" title={option.description}
					>{option.description}</span
				>
			</label>
		{/each}
	</RadioGroup.Root>
{/snippet}

{#snippet text(field: Field, key: TextKey, placeholder: string, mono = false)}
	<Input
		id="{id}-{field}"
		value={draft[key]}
		{placeholder}
		class={mono ? 'font-mono' : ''}
		disabled={saving}
		autocomplete="off"
		spellcheck={false}
		oninput={(event) => (draft[key] = event.currentTarget.value)}
		onblur={() => touched.add(field)}
		aria-invalid={problem(field) ? true : undefined}
		aria-describedby={described(field)}
	/>
{/snippet}

{#snippet choiceItem(choice: Choice)}
	<Select.Item value={choice.value} label={choice.label} disabled={Boolean(choice.blocked)}>
		<div class="grid min-w-0">
			<span class="truncate">{choice.label}</span>
			{#if choice.blocked || choice.detail}
				<span class="text-muted-foreground truncate text-xs">{choice.blocked || choice.detail}</span
				>
			{/if}
		</div>
	</Select.Item>
{/snippet}

{#snippet simpleSelect(
	field: string,
	value: string,
	options: { value: string; label: string }[],
	onChange: (value: string) => void,
	label?: string
)}
	<Select.Root type="single" {value} onValueChange={onChange} disabled={saving}>
		<Select.Trigger
			id="{id}-{field}"
			class="bg-background dark:hover:bg-input/30 w-full"
			aria-label={label}
		>
			{options.find((option) => option.value === value)?.label ?? 'Choose One'}
		</Select.Trigger>
		<Select.Content class="max-h-72">
			{#each options as option (option.value)}
				<Select.Item value={option.value} label={option.label} />
			{/each}
		</Select.Content>
	</Select.Root>
{/snippet}

{#snippet basics()}
	<div class="grid gap-4 sm:grid-cols-2">
		<FieldBlock
			id="{id}-name"
			label="Name"
			help="How the VM is shown in Sylve. Letters, digits, hyphens and underscores."
			error={problem('name')}
		>
			{@render text('name', 'name', 'Name for the VM')}
		</FieldBlock>
		<FieldBlock
			id="{id}-rid"
			label="ID"
			help="A number from 1 to 9999. VMs and jails share these IDs, and Sylve suggests the next free one."
			error={problem('rid')}
		>
			{@render text('rid', 'rid', '1–9999', true)}
		</FieldBlock>
	</div>
	<FieldBlock
		id="{id}-description"
		label="Description"
		help="Notes for you and other admins. Up to 1024 bytes."
		error={problem('description')}
	>
		<Textarea
			id="{id}-description"
			value={draft.description}
			rows={4}
			placeholder="Optional Notes"
			class="min-h-24"
			disabled={saving}
			oninput={(event) => (draft.description = event.currentTarget.value)}
			onblur={() => touched.add('description')}
			aria-invalid={problem('description') ? true : undefined}
			aria-describedby={described('description')}
		/>
	</FieldBlock>
	<FieldBlock
		id="{id}-media"
		label="Install Media"
		help="An ISO or disk image to boot from. Download images in Tools › Downloader. With Cloud-Init on, pick a cloud image."
		error={problem('media')}
	>
		{@const choice = context.media.find((entry) => entry.value === draft.media)}
		<Select.Root
			type="single"
			value={draft.media || 'none'}
			onValueChange={(value) => {
				draft.media = value === 'none' ? '' : value;
				touched.add('media');
			}}
			disabled={saving}
		>
			<Select.Trigger
				id="{id}-media"
				class="bg-background dark:hover:bg-input/30 w-full"
				aria-invalid={problem('media') ? true : undefined}
				aria-describedby={described('media')}
			>
				<span class="truncate">{choice?.label ?? (draft.media ? 'Missing Image' : 'None')}</span>
			</Select.Trigger>
			<Select.Content class="max-h-72">
				<Select.Item value="none" label="None" />
				{#each context.media as entry (entry.value)}
					{@render choiceItem(entry)}
				{/each}
			</Select.Content>
		</Select.Root>
	</FieldBlock>
{/snippet}

{#snippet hardware()}
	<FieldBlock
		id="{id}-cpu"
		label="CPU"
		help="Sockets × cores × threads gives the number of vCPUs the guest sees."
		error={problem('cpu')}
		labelFor={false}
	>
		{#snippet extra()}
			<span class="text-muted-foreground text-xs tabular-nums">
				{vcpus ? `${vcpus} ${vcpus === 1 ? 'vCPU' : 'vCPUs'}` : ''}
			</span>
		{/snippet}
		<div class="grid grid-cols-3 gap-2" role="group" aria-labelledby="{id}-cpu-heading">
			{#each CPU_FIELDS as [key, label] (key)}
				<div class="grid gap-1">
					<span class="text-muted-foreground text-xs">{label}</span>
					<Input
						id="{id}-cpu-{key}"
						value={draft[key]}
						inputmode="numeric"
						aria-label={label}
						class="font-mono"
						disabled={saving}
						oninput={(event) => (draft[key] = event.currentTarget.value)}
						onblur={() => touched.add('cpu')}
						aria-invalid={problem('cpu') ? true : undefined}
						aria-describedby={described('cpu')}
					/>
				</div>
			{/each}
		</div>
	</FieldBlock>
	<FieldBlock
		id="{id}-memory"
		label="Memory"
		help="RAM for the guest, like 2 GiB or 512 MiB. At least 128 MiB."
		error={problem('memory')}
	>
		{@render text('memory', 'memory', 'Memory')}
	</FieldBlock>
	<div class="min-w-0 space-y-1">
		<CPUSelector
			bind:open={pinningOpen}
			bind:pinnedCPUs={draft.pinning}
			node={host}
			vms={others}
			coreSelectionLimit={vcpus}
		/>
		{#if problem('pinning')}
			<p class="text-destructive text-xs">{problem('pinning')}</p>
		{/if}
	</div>
	<FieldBlock
		id="{id}-pci"
		label="PCI Passthrough"
		help="Give the guest a host device. Mark devices for passthrough in System › PCI Passthrough first."
		error={problem('pci')}
		labelFor={false}
	>
		{#if !hostAdmin}
			<p class="text-muted-foreground rounded-md border px-3 py-2 text-sm">
				Only host administrators can pass devices through.
			</p>
		{:else if !passable.length}
			<p class="text-muted-foreground rounded-md border px-3 py-2 text-sm">
				No devices are set up for passthrough on this node.
			</p>
		{:else}
			<div class="grid gap-2 sm:grid-cols-2" role="group" aria-labelledby="{id}-pci-heading">
				{#each passable as item (item.pptId)}
					<div class="flex items-start gap-2.5 rounded-md border px-3 py-2">
						<Checkbox
							id="{id}-pci-{item.pptId}"
							checked={draft.pci.includes(item.pptId)}
							disabled={saving}
							onCheckedChange={(value) =>
								(draft.pci =
									value === true
										? [...draft.pci, item.pptId]
										: draft.pci.filter((entry) => entry !== item.pptId))}
						/>
						<Label for="{id}-pci-{item.pptId}" class="grid min-w-0 gap-0.5 font-normal">
							<span class="truncate">{item.device.names.device || 'Unknown Device'}</span>
							<span class="text-muted-foreground truncate text-xs">
								{item.device.names.vendor} · {getPCIDeviceId(item.device)}
							</span>
						</Label>
					</div>
				{/each}
			</div>
		{/if}
	</FieldBlock>
{/snippet}

{#snippet storage()}
	<section class="space-y-3">
		<FieldBlock
			id="{id}-diskType"
			label="Disk"
			help="The VM’s first disk. You can add more disks after creating it."
			error={problem('diskType')}
			labelFor={false}
		>
			{@render cards('diskType', draft.diskType, DISKS, (value) => {
				draft.diskType = value as DiskType;
			})}
		</FieldBlock>
	</section>
	{#if draft.diskType !== 'none'}
		<FieldBlock
			id="{id}-pool"
			label="Pool"
			help="The ZFS pool that holds the disk."
			error={problem('pool')}
		>
			<Select.Root
				type="single"
				value={draft.pool}
				onValueChange={(value) => {
					draft.pool = value;
					touched.add('pool');
				}}
				disabled={saving}
			>
				<Select.Trigger
					id="{id}-pool"
					class="bg-background dark:hover:bg-input/30 w-full"
					aria-invalid={problem('pool') ? true : undefined}
					aria-describedby={described('pool')}
				>
					{#if draft.pool}
						{draft.pool}
					{:else}
						<span class="text-muted-foreground">Choose a Pool</span>
					{/if}
				</Select.Trigger>
				<Select.Content>
					{#each context.pools as pool (pool.name)}
						{@render choiceItem({
							value: pool.name,
							label: pool.name,
							detail:
								pool.free === null
									? ''
									: `${formatBytesBinary(pool.free, { fallback: '0 B' })} free`,
							blocked: pool.blocked
						})}
					{:else}
						<p class="text-muted-foreground px-2 py-1.5 text-sm">There are no pools.</p>
					{/each}
				</Select.Content>
			</Select.Root>
		</FieldBlock>
		<div class="grid gap-4 sm:grid-cols-2">
			<FieldBlock
				id="{id}-size"
				label="Size"
				help="How big the disk is, like 16 GiB. At least 128 MiB."
				error={problem('size')}
			>
				{@render text('size', 'size', 'Size')}
			</FieldBlock>
			<FieldBlock
				id="{id}-diskEmulation"
				label="Emulation"
				help="How the guest sees the disk. NVMe and VirtIO are fastest; AHCI (SATA) works with almost any guest."
				error={problem('diskEmulation')}
			>
				{@render simpleSelect('diskEmulation', draft.diskEmulation, DISK_EMULATION, (value) => {
					draft.diskEmulation = value as Draft['diskEmulation'];
				})}
			</FieldBlock>
		</div>
	{/if}
{/snippet}

{#snippet network()}
	<FieldBlock
		id="{id}-switch"
		label="Switch"
		help="The network the VM connects to. User Mode (SLIRP) gives outbound access only. You can add more networks later."
		error={problem('switch')}
	>
		{@const choice = context.switches.find((entry) => entry.value === draft.switchName)}
		<Select.Root
			type="single"
			value={draft.switchName || 'none'}
			onValueChange={(value) => {
				draft.switchName = value === 'none' ? '' : value;
				draft.mac = '';
				touched.add('switch');
			}}
			disabled={saving}
		>
			<Select.Trigger
				id="{id}-switch"
				class="bg-background dark:hover:bg-input/30 w-full"
				aria-invalid={problem('switch') ? true : undefined}
				aria-describedby={described('switch')}
			>
				{choice?.label ?? (draft.switchName ? draft.switchName : 'No Network')}
			</Select.Trigger>
			<Select.Content class="max-h-72">
				<Select.Item value="none" label="No Network" />
				{#each context.switches as entry (entry.value)}
					{@render choiceItem(entry)}
				{/each}
			</Select.Content>
		</Select.Root>
	</FieldBlock>
	{#if draft.switchName}
		<div class="grid gap-4 sm:grid-cols-2">
			<FieldBlock
				id="{id}-nicEmulation"
				label="Emulation"
				help="The network card the guest sees. Intel E1000 works almost everywhere; VirtIO is faster but needs drivers on some guests."
				error={problem('nicEmulation')}
			>
				{@render simpleSelect('nicEmulation', draft.nicEmulation, NIC_EMULATION, (value) => {
					draft.nicEmulation = value as Draft['nicEmulation'];
				})}
			</FieldBlock>
			<FieldBlock
				id="{id}-mac"
				label="MAC Address"
				help="A MAC object from Network › Objects, or leave it to Sylve to generate one."
				error={problem('mac')}
			>
				{@const mac = macs.find((entry) => entry.value === draft.mac)}
				<Select.Root
					type="single"
					value={draft.mac || 'auto'}
					onValueChange={(value) => (draft.mac = value === 'auto' ? '' : value)}
					disabled={saving}
				>
					<Select.Trigger id="{id}-mac" class="bg-background dark:hover:bg-input/30 w-full">
						<span class="truncate">{mac?.label ?? 'Generate Automatically'}</span>
					</Select.Trigger>
					<Select.Content class="max-h-72">
						<Select.Item value="auto" label="Generate Automatically" />
						{#each macs as entry (entry.value)}
							{@render choiceItem(entry)}
						{/each}
					</Select.Content>
				</Select.Root>
			</FieldBlock>
		</div>
	{/if}
{/snippet}

{#snippet consoleStep()}
	<div class="grid gap-2 sm:grid-cols-3">
		<Toggle
			id="{id}-vnc"
			label="VNC Console"
			help="A graphical console you can open from Sylve or a VNC client."
			checked={draft.vnc}
			disabled={saving}
			onChange={(value) => (draft.vnc = value)}
		/>
		<Toggle
			id="{id}-vncWait"
			label="Wait for VNC"
			help="The guest doesn’t boot until a VNC client connects, so you can watch early boot messages."
			checked={draft.vnc && draft.vncWait}
			disabled={saving}
			blocked={draft.vnc ? '' : 'Turn on the VNC console first'}
			onChange={(value) => (draft.vncWait = value)}
		/>
		<Toggle
			id="{id}-serial"
			label="Serial Console"
			help="A text console you can open from Sylve, useful for guests without a display."
			checked={draft.serial}
			disabled={saving}
			onChange={(value) => (draft.serial = value)}
		/>
	</div>
	{#if draft.vnc}
		<div class="grid gap-4 sm:grid-cols-2">
			<FieldBlock
				id="{id}-vncPort"
				label="Port"
				help="The TCP port VNC listens on. Sylve suggests the next free one from 5900."
				error={problem('vncPort')}
			>
				{@render text('vncPort', 'vncPort', '1–65535', true)}
			</FieldBlock>
			<FieldBlock
				id="{id}-vncBind"
				label="Listen Address"
				help="The address VNC listens on. 127.0.0.1 keeps it reachable only through Sylve."
				error={problem('vncBind')}
			>
				{@render text('vncBind', 'vncBind', 'IPv4 or IPv6 Address', true)}
			</FieldBlock>
			<FieldBlock
				id="{id}-vncPassword"
				label="Password"
				help="Needed by VNC clients that connect directly. No commas."
				error={problem('vncPassword')}
			>
				{#snippet extra()}
					<Button
						type="button"
						variant="secondary"
						size="sm"
						class="h-6 gap-1.5 px-2 text-xs"
						disabled={saving}
						onclick={() => (draft.vncPassword = generatePassword())}
					>
						<span class="icon-[lucide--refresh-cw] size-3.5" aria-hidden="true"></span>
						New
					</Button>
				{/snippet}
				{@render text('vncPassword', 'vncPassword', 'Optional', true)}
			</FieldBlock>
			<FieldBlock
				id="{id}-vncResolution"
				label="Resolution"
				help="The screen size the guest sees."
				error={problem('vncResolution')}
			>
				{@render simpleSelect('vncResolution', draft.vncResolution, resolutions, (value) => {
					draft.vncResolution = value;
				})}
			</FieldBlock>
		</div>
	{/if}
	<section class="space-y-3">
		<FieldBlock
			id="{id}-bootRom"
			label="Boot Firmware"
			help="UEFI boots most modern guests. UEFI + CSM adds a legacy BIOS for older ones. None loads no firmware and is only for debugging."
			error={problem('bootRom')}
			labelFor={false}
		>
			{@render cards('bootRom', draft.bootRom, bootRomChoices(architecture), (value) => {
				draft.bootRom = value as Draft['bootRom'];
			})}
		</FieldBlock>
	</section>
	<div class="grid gap-2 sm:grid-cols-2">
		<Toggle
			id="{id}-tpm"
			label="TPM"
			help="An emulated TPM 2.0 chip. Windows 11 needs it."
			checked={draft.tpm}
			disabled={saving}
			onChange={(value) => (draft.tpm = value)}
		/>
		<Toggle
			id="{id}-startAtBoot"
			label="Start When the Node Boots"
			help="Sylve starts the VM after the node boots, in start order."
			checked={draft.startAtBoot}
			disabled={saving}
			onChange={(value) => (draft.startAtBoot = value)}
		/>
	</div>
	<div class="grid gap-4 sm:grid-cols-2">
		<FieldBlock
			id="{id}-timeOffset"
			label="Clock"
			help="Windows guests usually expect local time; most others expect UTC."
			class={draft.startAtBoot ? '' : 'sm:col-span-2'}
		>
			{@render simpleSelect(
				'timeOffset',
				draft.timeOffset,
				[
					{ value: 'utc', label: 'UTC' },
					{ value: 'localtime', label: 'Local Time' }
				],
				(value) => (draft.timeOffset = value as Draft['timeOffset'])
			)}
		</FieldBlock>
		{#if draft.startAtBoot}
			<FieldBlock
				id="{id}-startOrder"
				label="Start Order"
				help="Lower numbers start first."
				error={problem('startOrder')}
			>
				{@render text('startOrder', 'startOrder', '0', true)}
			</FieldBlock>
		{/if}
	</div>
{/snippet}

{#snippet yaml(
	key: 'cloudInitData' | 'cloudInitMeta' | 'cloudInitNetwork',
	label: string,
	placeholder: string,
	help: string,
	rows: number,
	fill = false
)}
	{@const field = key === 'cloudInitNetwork' ? null : key}
	<FieldBlock
		id="{id}-{key}"
		{label}
		{help}
		error={field ? problem(field) : ''}
		class={fill ? 'flex flex-col' : ''}
	>
		<Textarea
			id="{id}-{key}"
			value={draft[key]}
			{rows}
			{placeholder}
			class="font-mono text-sm {fill ? 'flex-1' : ''}"
			spellcheck={false}
			disabled={saving}
			oninput={(event) => (draft[key] = event.currentTarget.value)}
			onblur={() => field && touched.add(field)}
			aria-invalid={field && problem(field) ? true : undefined}
			aria-describedby={field ? described(field) : undefined}
		/>
	</FieldBlock>
{/snippet}

{#snippet extras()}
	<div class="grid gap-2 sm:grid-cols-3">
		<Toggle
			id="{id}-cloudInit"
			label="Cloud-Init"
			help="Sets up the guest on first boot from a cloud image: users, keys, hostname and network."
			checked={draft.cloudInit}
			disabled={saving}
			onChange={(value) => (draft.cloudInit = value)}
		/>
		<Toggle
			id="{id}-guestAgent"
			label="QEMU Guest Agent"
			help="Lets Sylve read the guest’s OS and addresses when the agent runs inside it."
			checked={draft.guestAgent}
			disabled={saving}
			onChange={(value) => (draft.guestAgent = value)}
		/>
		<Toggle
			id="{id}-ignoreUMSR"
			label="Ignore MSRs"
			help="Some guests crash on model-specific CPU registers (MSRs) bhyve doesn’t emulate. This makes bhyve ignore them."
			checked={draft.ignoreUMSR || draft.bootRom === 'uefi_csmwrap'}
			disabled={saving}
			blocked={draft.bootRom === 'uefi_csmwrap' ? 'UEFI + CSM turns it on' : ''}
			onChange={(value) => (draft.ignoreUMSR = value)}
		/>
	</div>
	{#if draft.cloudInit}
		<FieldBlock
			id="{id}-template"
			label="Template"
			help="Fills the fields below from a template. Make templates in Tools › Cloud Init Templates."
		>
			<Select.Root
				type="single"
				value={chosenTemplate}
				onValueChange={applyTemplate}
				disabled={saving || !templates.length}
			>
				<Select.Trigger id="{id}-template" class="bg-background dark:hover:bg-input/30 w-full">
					{#if !templates.length}
						<span class="text-muted-foreground">No Templates on This Node</span>
					{:else}
						{@const template = templates.find((entry) => String(entry.id) === chosenTemplate)}
						{#if template}
							<span class="truncate">{template.name}</span>
						{:else}
							<span class="text-muted-foreground">Choose a Template</span>
						{/if}
					{/if}
				</Select.Trigger>
				<Select.Content class="max-h-72">
					{#each templates as template (template.id)}
						<Select.Item value={String(template.id)} label={template.name} />
					{/each}
				</Select.Content>
			</Select.Root>
		</FieldBlock>
		{@render yaml(
			'cloudInitData',
			'User Data',
			'YAML Starting With #cloud-config',
			'The #cloud-config YAML: users, keys, packages and commands.',
			6
		)}
		<div class="grid gap-4 sm:grid-cols-2">
			{@render yaml(
				'cloudInitMeta',
				'Meta Data',
				'YAML With instance-id',
				'The instance ID and hostname, as YAML.',
				5,
				true
			)}
			{@render yaml(
				'cloudInitNetwork',
				'Network Config',
				'Optional',
				'Optional network configuration as YAML. Leave it empty for DHCP.',
				5,
				true
			)}
		</div>
	{/if}
	<FieldBlock
		id="{id}-extraOptions"
		label="Extra bhyve Options"
		help="Advanced: extra bhyve arguments, one per line. Only host administrators can set them."
		error={problem('extraOptions')}
	>
		<Textarea
			id="{id}-extraOptions"
			value={draft.extraOptions}
			rows={3}
			placeholder={hostAdmin ? 'One Option per Line' : 'Host Administrators Only'}
			class="font-mono text-sm"
			spellcheck={false}
			disabled={saving || !hostAdmin}
			oninput={(event) => (draft.extraOptions = event.currentTarget.value)}
			onblur={() => touched.add('extraOptions')}
			aria-invalid={problem('extraOptions') ? true : undefined}
			aria-describedby={described('extraOptions')}
		/>
	</FieldBlock>
{/snippet}

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open && !saving) onClose();
	}}
>
	<Dialog.Content
		class="flex h-[min(46rem,calc(100dvh-2rem))] flex-col gap-0 overflow-hidden p-0 sm:max-w-4xl"
		showCloseButton={false}
		escapeKeydownBehavior={saving || pinningOpen ? 'ignore' : 'close'}
		interactOutsideBehavior="ignore"
		aria-busy={saving}
	>
		<form class="flex min-h-0 flex-1 flex-col" onsubmit={onSubmit} novalidate>
			<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
				<Dialog.Header class="min-w-0 text-left">
					<Dialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
						<span
							class="icon-[material-symbols--monitor-outline] text-zen-highlight-foreground size-5 shrink-0"
							aria-hidden="true"
						></span>
						New VM
					</Dialog.Title>
					<Dialog.Description class="sr-only">
						Create a virtual machine on {host}.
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
						'aria-label': STEPS[index]?.label ?? 'VM settings',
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
							{:else if step === 'hardware'}
								{@render hardware()}
							{:else if step === 'storage'}
								{@render storage()}
							{:else if step === 'network'}
								{@render network()}
							{:else if step === 'console'}
								{@render consoleStep()}
							{:else}
								{@render extras()}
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
							Create VM
						{/if}
					</Button>
				</div>
			</div>
		</form>
	</Dialog.Content>
</Dialog.Root>
