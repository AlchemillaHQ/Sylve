<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { getBasicInfoResult } from '$lib/api/info/basic';
	import { getBasicSettings } from '$lib/api/system/settings';
	import { modifyIgnoreUMSR, modifyQemuGuestAgent } from '$lib/api/vm/vm';
	import Panel from '$lib/components/zen/Dashboard/Panel.svelte';
	import { allowed, hostDetail, nodePath } from '$lib/stores/permissions.svelte';
	import type { Architecture } from '$lib/types/info/cpu';
	import { asResult, isAPIResponse } from '$lib/utils/http';
	import { onDestroy, onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { BOOT_ROMS } from '../../Create/create';
	import Toggle from '../../Create/Toggle.svelte';
	import { actionBlock, editBlock } from '../../vms';
	import { getVMPage } from '../context';
	import EditButton from '../EditButton.svelte';
	import Fact from '../Fact.svelte';
	import CloudInit from './CloudInit.svelte';
	import Extra from './Extra.svelte';
	import Firmware from './Firmware.svelte';
	import { clockLabel, cloudInitFacts, hasCloudInit, optionProblem, seconds } from './options';
	import Startup from './Startup.svelte';

	type Switch = 'agent' | 'msrs';
	type Editing = 'startup' | 'firmware' | 'extra' | 'cloudInit';

	const SHOWN = 4;
	const page = getVMPage();
	const { hostname, rid } = page;
	const path = `/vm/${rid}`;
	const lifetime = new AbortController();
	const canOptions = allowed('Guest.Config.Options', path);
	const canHardware = allowed('Guest.Config.HWType', path);
	const canCloudInit = allowed('Guest.Config.Cloudinit', path);
	const hostAdmin = allowed('Sys.Modify', nodePath(hostname));

	let architecture = $state<Architecture | undefined>(undefined);
	let wolService = $state<boolean | null>(null);
	let editing = $state<Editing | null>(null);
	let switching = $state<{ kind: Switch; value: boolean } | null>(null);

	let vm = $derived(page.vm);
	let blocks = $derived.by(() => {
		if (!vm) return null;
		const firmware = editBlock(vm, canHardware);
		const clock = editBlock(vm, canOptions);
		return {
			startup: actionBlock(vm, canOptions, 'You can’t change this'),
			firmware,
			clock,
			firmwareButton:
				firmware && clock ? (firmware === 'You can’t change this' ? clock : firmware) : '',
			agent: editBlock(vm, canOptions),
			msrs:
				editBlock(vm, canHardware) ||
				(vm.bootRom === 'uefi_csmwrap' && vm.ignoreUMSR ? 'UEFI + CSM needs it' : ''),
			extra: editBlock(vm, hostAdmin, 'Only host administrators can change these'),
			cloudInit: editBlock(vm, canCloudInit)
		};
	});
	let extras = $derived(vm?.extraBhyveOptions ?? []);
	let cloud = $derived(vm && hasCloudInit(vm) ? cloudInitFacts(vm) : null);

	async function load() {
		const options = { hostname, signal: lifetime.signal };
		const [basic, settings] = await Promise.all([
			asResult(getBasicInfoResult(options)),
			hostDetail(hostname, () => asResult(getBasicSettings(hostname)), null)
		]);
		if (lifetime.signal.aborted) return;
		if (basic && !isAPIResponse(basic)) architecture = basic.architecture;
		if (settings && !isAPIResponse(settings)) {
			wolService = settings.services.includes('wol-server');
		}
	}

	void load().catch(() => undefined);
	onMount(() => page.onRefresh(load));
	onDestroy(() => lifetime.abort());

	async function flip(kind: Switch, value: boolean) {
		if (!vm || switching) return;
		const name = vm.name;
		const label = kind === 'agent' ? 'QEMU Guest Agent' : 'Ignore MSRs';
		switching = { kind, value };
		try {
			const response =
				kind === 'agent'
					? await modifyQemuGuestAgent(rid, value, { hostname })
					: await modifyIgnoreUMSR(rid, value, { hostname });
			if (lifetime.signal.aborted) return;
			if (response.status === 'success') {
				toast.success(`${label} turned ${value ? 'on' : 'off'} for ${name}`, {
					position: 'bottom-center'
				});
				await page.refresh();
			} else {
				toast.error(optionProblem(response, `${label} couldn’t be changed.`).message, {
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

	function saved() {
		void page.refresh();
	}
</script>

{#if vm && blocks}
	<div class="grid gap-4 @3xl:grid-cols-2">
		<Panel title="Startup and Shutdown" icon="icon-[lucide--power]" divided>
			{#snippet aside()}
				<EditButton blocked={blocks.startup} onclick={() => (editing = 'startup')} />
			{/snippet}
			<dl class="grid grid-cols-2 gap-x-6 gap-y-4 @xl:grid-cols-4">
				<Fact label="Start at Boot" value={vm.startAtBoot ? 'Yes' : 'No'} />
				<Fact label="Start Order" value={String(vm.startOrder)} muted={!vm.startAtBoot} />
				<Fact label="Shutdown Wait" value={seconds(vm.shutdownWaitTime)} />
				<Fact label="Wake on LAN">
					{vm.wol ? 'On' : 'Off'}
					{#if vm.wol && wolService === false}
						<span class="text-muted-foreground" title="Turn it on in System › Services">
							· Service Off</span
						>
					{/if}
				</Fact>
			</dl>
		</Panel>

		<Panel title="Firmware and Clock" icon="icon-[lucide--microchip]" divided>
			{#snippet aside()}
				<EditButton blocked={blocks.firmwareButton} onclick={() => (editing = 'firmware')} />
			{/snippet}
			<dl class="grid grid-cols-2 gap-x-6 gap-y-4">
				<Fact label="Boot Firmware" value={BOOT_ROMS[vm.bootRom]?.label ?? vm.bootRom} />
				<Fact label="Clock" value={clockLabel(vm.timeOffset)} />
			</dl>
		</Panel>

		<Panel title="Guest" icon="icon-[lucide--bot]" divided>
			<div class="grid gap-2 @xl:grid-cols-2">
				<Toggle
					id="vm-{rid}-agent"
					label="QEMU Guest Agent"
					help="Lets Sylve read the guest’s OS and addresses when the agent runs inside it."
					checked={checked('agent', vm.qemuGuestAgent)}
					disabled={switching !== null}
					blocked={blocks.agent}
					onChange={(value) => void flip('agent', value)}
				/>
				<Toggle
					id="vm-{rid}-msrs"
					label="Ignore MSRs"
					help="Some guests crash on model-specific CPU registers (MSRs) bhyve doesn’t emulate. This makes bhyve ignore them."
					checked={checked('msrs', vm.ignoreUMSR)}
					disabled={switching !== null}
					blocked={blocks.msrs}
					onChange={(value) => void flip('msrs', value)}
				/>
			</div>
		</Panel>

		<Panel title="Extra bhyve Options" icon="icon-[lucide--terminal]" divided>
			{#snippet aside()}
				<EditButton blocked={blocks.extra} onclick={() => (editing = 'extra')} />
			{/snippet}
			{#if extras.length === 0}
				<p class="text-muted-foreground text-sm">None</p>
			{:else}
				<ul class="grid min-w-0 gap-0.5">
					{#each extras.slice(0, SHOWN) as line, index (index)}
						<li class="truncate font-mono text-xs leading-5" title={line}>{line}</li>
					{/each}
					{#if extras.length > SHOWN}
						<li class="text-muted-foreground text-xs leading-5">
							{extras.length - SHOWN} more
						</li>
					{/if}
				</ul>
			{/if}
		</Panel>

		<Panel title="Cloud-Init" icon="icon-[lucide--cloud-cog]" class="@3xl:col-span-2" divided>
			{#snippet aside()}
				<EditButton blocked={blocks.cloudInit} onclick={() => (editing = 'cloudInit')} />
			{/snippet}
			{#if cloud}
				<dl class="grid grid-cols-2 gap-x-6 gap-y-4 @xl:grid-cols-4">
					<Fact label="Hostname" value={cloud.hostname || 'Not Set'} muted={!cloud.hostname} />
					<Fact
						label="Instance ID"
						value={cloud.instance || 'Not Set'}
						mono={Boolean(cloud.instance)}
						muted={!cloud.instance}
					/>
					<Fact
						label="User Data"
						value={cloud.lines ? `${cloud.lines} ${cloud.lines === 1 ? 'Line' : 'Lines'}` : 'Empty'}
						muted={!cloud.lines}
					/>
					<Fact label="Network" value={cloud.network ? 'Custom' : 'DHCP'} />
				</dl>
			{:else}
				<p class="text-muted-foreground text-sm">Not set up.</p>
			{/if}
		</Panel>
	</div>

	{#if editing === 'startup'}
		<Startup {hostname} {vm} onClose={() => (editing = null)} onSaved={saved} />
	{:else if editing === 'firmware'}
		<Firmware
			{hostname}
			{vm}
			{architecture}
			firmwareBlock={blocks.firmware}
			clockBlock={blocks.clock}
			onClose={() => (editing = null)}
			onSaved={saved}
		/>
	{:else if editing === 'extra'}
		<Extra {hostname} {vm} onClose={() => (editing = null)} onSaved={saved} />
	{:else if editing === 'cloudInit'}
		<CloudInit {hostname} {vm} onClose={() => (editing = null)} onSaved={saved} />
	{/if}
{:else}
	<div class="grid gap-4 @3xl:grid-cols-2" role="status">
		<span class="sr-only">Loading the VM</span>
		{#each [0, 1, 2, 3] as index (index)}
			<div class="bg-card space-y-3 rounded-lg border p-4">
				<span class="bg-muted block h-4 w-32 animate-pulse rounded-md" aria-hidden="true"></span>
				<span class="bg-muted block h-9 animate-pulse rounded-md" aria-hidden="true"></span>
			</div>
		{/each}
	</div>
{/if}
