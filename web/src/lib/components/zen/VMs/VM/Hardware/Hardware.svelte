<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { getBasicInfoResult } from '$lib/api/info/basic';
	import { getRAMInfoResult } from '$lib/api/info/ram';
	import { getPCIDevices, getPPTDevices } from '$lib/api/system/pci';
	import { getVMsResult, modifySerialConsole, modifyTPM } from '$lib/api/vm/vm';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Popover from '$lib/components/ui/popover/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import Panel from '$lib/components/zen/Dashboard/Panel.svelte';
	import { allowed, hostDetail, nodePath } from '$lib/stores/permissions.svelte';
	import type { VM } from '$lib/types/vm/vm';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { asResult, isAPIResponse } from '$lib/utils/http';
	import { buildPassablePCI, getPCIDeviceId, type PassablePCIDevice } from '$lib/utils/system/pci';
	import { onDestroy, onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import Toggle from '../../Create/Toggle.svelte';
	import { editBlock, requestError, vcpus } from '../../vms';
	import { getVMPage } from '../context';
	import EditButton from '../EditButton.svelte';
	import Fact from '../Fact.svelte';
	import Display from './Display.svelte';
	import { pinGroups, pinLabel, pinsOf } from './hardware';
	import Memory from './Memory.svelte';
	import Passthrough from './Passthrough.svelte';
	import Processor from './Processor.svelte';

	type Dialog = 'processor' | 'memory' | 'display' | 'passthrough';
	type Switch = 'serial' | 'tpm';

	const page = getVMPage();
	const { hostname, rid } = page;
	const path = `/vm/${rid}`;
	const hostAdmin = allowed('Sys.Modify', nodePath(hostname));
	const lifetime = new AbortController();

	let others = $state.raw<VM[]>([]);
	let maxVCPUs = $state(0);
	let hostMemory = $state.raw<{ total: number; free: number } | null>(null);
	let passable = $state.raw<PassablePCIDevice[]>([]);
	let editing = $state<Dialog | null>(null);
	let switching = $state<{ kind: Switch; value: boolean } | null>(null);

	let vm = $derived(page.vm);
	let blocks = $derived(
		vm
			? {
					processor: editBlock(vm, allowed('Guest.Config.CPU', path)),
					memory: editBlock(vm, allowed('Guest.Config.Memory', path)),
					display: editBlock(vm, allowed('Guest.Config.HWType', path)),
					tpm: editBlock(vm, allowed('Guest.Config.HWType', path)),
					serial: editBlock(vm, allowed('Guest.Config.Options', path)),
					passthrough: hostAdmin
						? editBlock(vm, true)
						: 'Only host administrators can pass devices through'
				}
			: null
	);
	let groups = $derived(vm ? pinGroups(pinsOf(vm)) : []);
	let pinText = $derived(pinLabel(groups));
	let pinned = $derived(groups.reduce((total, group) => total + group.count, 0));
	let assigned = $derived(
		(vm?.pciDevices ?? []).map((pptId) => ({
			pptId,
			device: passable.find((item) => item.pptId === pptId)?.device ?? null
		}))
	);

	async function load() {
		const options = { hostname, signal: lifetime.signal };
		const [list, basic, ram, pci, ppt] = await Promise.all([
			asResult(getVMsResult(options)),
			asResult(getBasicInfoResult(options)),
			hostDetail(hostname, () => asResult(getRAMInfoResult(options)), null),
			hostAdmin ? asResult(getPCIDevices(hostname)) : null,
			hostAdmin ? asResult(getPPTDevices(hostname)) : null
		]);
		if (lifetime.signal.aborted) return;
		if (Array.isArray(list)) others = list.filter((entry) => entry.rid !== rid);
		if (basic && !isAPIResponse(basic)) maxVCPUs = basic.maxVCPUs ?? 0;
		if (ram && !isAPIResponse(ram)) hostMemory = { total: ram.total, free: ram.free };
		if (Array.isArray(pci) && Array.isArray(ppt)) passable = buildPassablePCI(pci, ppt);
	}

	void load().catch(() => undefined);

	onMount(() => page.onRefresh(load));
	onDestroy(() => lifetime.abort());

	async function flip(kind: Switch, value: boolean) {
		if (!vm || switching) return;
		const name = vm.name;
		const label = kind === 'serial' ? 'Serial console' : 'TPM';
		switching = { kind, value };
		try {
			const response =
				kind === 'serial'
					? await modifySerialConsole(rid, value, { hostname })
					: await modifyTPM(rid, value, { hostname });
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				toast.success(`${label} turned ${value ? 'on' : 'off'} for ${name}`, {
					position: 'bottom-center'
				});
				await page.refresh();
			} else {
				toast.error(requestError(response, `${label} couldn’t be changed.`), {
					position: 'bottom-center'
				});
			}
		} catch {
			if (!lifetime.signal.aborted) {
				toast.error(`${label} couldn’t be changed.`, { position: 'bottom-center' });
			}
		} finally {
			if (!lifetime.signal.aborted) switching = null;
		}
	}

	function checked(kind: Switch, current: boolean): boolean {
		return switching?.kind === kind ? switching.value : current;
	}
</script>

{#snippet bar(className: string)}
	<span class="bg-muted block animate-pulse rounded-md {className}" aria-hidden="true"></span>
{/snippet}

{#if vm && blocks}
	<div class="grid gap-4 @3xl:grid-cols-2">
		<Panel title="Processor" icon="icon-[lucide--cpu]" divided>
			{#snippet aside()}
				<EditButton blocked={blocks.processor} onclick={() => (editing = 'processor')} />
			{/snippet}
			<dl class="flex flex-wrap gap-x-6 gap-y-4">
				<Fact label="vCPUs" value={String(vcpus(vm))} />
				<Fact label="Sockets" value={String(vm.cpuSockets)} />
				<Fact label="Cores" value={String(vm.cpuCores)} />
				<Fact label="Threads" value={String(vm.cpuThreads)} />
				<Fact label="CPU Pinning" muted={groups.length === 0} class="flex-[1_1_6rem]">
					{#if pinText.length <= 20}
						<span class="block truncate" title={pinText}>{pinText}</span>
					{:else}
						<span class="flex min-w-0 items-baseline gap-2">
							<span class="truncate">
								{pinned} Cores · {groups.length === 1
									? `Socket ${groups[0].socket}`
									: `${groups.length} Sockets`}
							</span>
							<Popover.Root>
								<Popover.Trigger>
									{#snippet child({ props })}
										<Button
											{...props}
											variant="link"
											size="sm"
											class="text-zen-highlight-foreground h-auto shrink-0 p-0 text-xs"
										>
											Show All
										</Button>
									{/snippet}
								</Popover.Trigger>
								<Popover.Content class="w-80 p-0" align="start" sideOffset={6}>
									<ScrollArea
										fade
										scrollbarYClasses="hidden"
										viewportProps={{ class: 'max-h-72 overscroll-contain' }}
									>
										<dl class="grid gap-3 p-3">
											{#each groups as group (group.socket)}
												<div class="grid gap-0.5">
													<dt class="text-muted-foreground text-xs">
														Socket {group.socket} · {group.count}
														{group.count === 1 ? 'Core' : 'Cores'}
													</dt>
													<dd class="font-mono text-xs leading-5 break-words">{group.cores}</dd>
												</div>
											{/each}
										</dl>
									</ScrollArea>
								</Popover.Content>
							</Popover.Root>
						</span>
					{/if}
				</Fact>
			</dl>
		</Panel>

		<Panel title="Memory" icon="icon-[lucide--memory-stick]" divided>
			{#snippet aside()}
				<EditButton blocked={blocks.memory} onclick={() => (editing = 'memory')} />
			{/snippet}
			<dl class="flex flex-wrap gap-x-6 gap-y-4">
				<Fact label="Memory" value={formatBytesBinary(vm.ram)} />
				{#if hostMemory}
					<Fact
						label="This Node"
						value="{formatBytesBinary(hostMemory.total)} · {formatBytesBinary(
							hostMemory.free
						)} Free"
					/>
				{/if}
			</dl>
		</Panel>

		<Panel title="Display" icon="icon-[material-symbols--monitor-outline]" divided>
			{#snippet aside()}
				<EditButton blocked={blocks.display} onclick={() => (editing = 'display')} />
			{/snippet}
			<dl class="grid grid-cols-3 gap-x-6 gap-y-4">
				<Fact label="VNC Console" value={vm.vncEnabled ? 'On' : 'Off'} />
				{#if vm.vncEnabled}
					<Fact label="Port" value={String(vm.vncPort)} />
					<Fact label="Listen Address" value={vm.vncBind || '127.0.0.1'} mono />
					<Fact label="Resolution" value={vm.vncResolution} />
					<Fact label="Password" value={vm.vncPassword ? 'Set' : 'None'} muted={!vm.vncPassword} />
					<Fact label="Wait for VNC" value={vm.vncWait ? 'Yes' : 'No'} />
				{/if}
			</dl>
		</Panel>

		<Panel title="Devices" icon="icon-[lucide--plug]" divided>
			<div class="grid gap-2">
				<Toggle
					id="vm-{rid}-serial"
					label="Serial Console"
					help="A text console you can open from Sylve, useful for guests without a display."
					checked={checked('serial', vm.serial)}
					disabled={switching !== null}
					blocked={blocks.serial}
					onChange={(value) => void flip('serial', value)}
				/>
				<Toggle
					id="vm-{rid}-tpm"
					label="TPM"
					help="An emulated TPM 2.0 chip. Windows 11 needs it."
					checked={checked('tpm', vm.tpmEmulation)}
					disabled={switching !== null}
					blocked={blocks.tpm}
					onChange={(value) => void flip('tpm', value)}
				/>
			</div>
		</Panel>

		<Panel
			title="PCI Passthrough"
			icon="icon-[lucide--circuit-board]"
			class="@3xl:col-span-2"
			divided
		>
			{#snippet aside()}
				<EditButton blocked={blocks.passthrough} onclick={() => (editing = 'passthrough')} />
			{/snippet}
			{#if assigned.length === 0}
				<p class="text-muted-foreground text-sm">No host devices are passed through.</p>
			{:else}
				<ul class="grid gap-2 @3xl:grid-cols-2">
					{#each assigned as entry (entry.pptId)}
						<li class="grid min-w-0 gap-0.5 rounded-md border px-3 py-2">
							{#if entry.device}
								<span class="truncate text-sm">
									{entry.device.names.device || 'Unknown Device'}
								</span>
								<span class="text-muted-foreground truncate text-xs">
									{entry.device.names.vendor} ·
									<span class="font-mono">{getPCIDeviceId(entry.device)}</span>
								</span>
							{:else}
								<span class="truncate text-sm">Passthrough ID {entry.pptId}</span>
								<span class="text-muted-foreground truncate text-xs">
									{hostAdmin ? 'No longer set up on this node' : 'Device details need host access'}
								</span>
							{/if}
						</li>
					{/each}
				</ul>
			{/if}
		</Panel>
	</div>

	{#if editing === 'processor'}
		<Processor
			{hostname}
			{vm}
			{others}
			{maxVCPUs}
			onClose={() => (editing = null)}
			onSaved={() => void page.refresh()}
		/>
	{:else if editing === 'memory'}
		<Memory
			{hostname}
			{vm}
			hostTotal={hostMemory?.total ?? null}
			onClose={() => (editing = null)}
			onSaved={() => void page.refresh()}
		/>
	{:else if editing === 'display'}
		<Display
			{hostname}
			{vm}
			{others}
			onClose={() => (editing = null)}
			onSaved={() => void page.refresh()}
		/>
	{:else if editing === 'passthrough'}
		<Passthrough
			{hostname}
			{vm}
			{passable}
			{others}
			onClose={() => (editing = null)}
			onSaved={() => void page.refresh()}
		/>
	{/if}
{:else}
	<div class="grid gap-4 @3xl:grid-cols-2" role="status">
		<span class="sr-only">Loading the VM</span>
		{#each [['Processor', 'icon-[lucide--cpu]'], ['Memory', 'icon-[lucide--memory-stick]'], ['Display', 'icon-[material-symbols--monitor-outline]'], ['Devices', 'icon-[lucide--plug]']] as [title, icon] (title)}
			<Panel {title} {icon} divided>
				<div class="grid grid-cols-2 gap-x-6 gap-y-4">
					{#each [0, 1, 2, 3] as index (index)}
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
