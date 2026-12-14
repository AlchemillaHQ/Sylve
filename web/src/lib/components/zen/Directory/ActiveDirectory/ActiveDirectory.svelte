<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { storage } from '$lib';
	import {
		checkADStatus,
		getActiveDirectory,
		getADStatus,
		getKerberosKeytabs,
		getKerberosRealms,
		setADEnabled
	} from '$lib/api/directory-services';
	import * as Breadcrumb from '$lib/components/ui/breadcrumb/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import Panel from '$lib/components/zen/Dashboard/Panel.svelte';
	import MenuAction from '$lib/components/zen/Storage/Disks/MenuAction.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import { formatDirectoryServiceError } from '$lib/utils/directory-services';
	import { getEnabledServicesForHostname } from '$lib/utils/enabled-services';
	import { getAPIErrorText } from '$lib/utils/http';
	import { useInterval } from 'runed';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import BlockedButton from '../../Datacenter/Backups/BlockedButton.svelte';
	import Dot from '../../Datacenter/Backups/Dot.svelte';
	import EditButton from '../../VMs/VM/EditButton.svelte';
	import Fact from '../../VMs/VM/Fact.svelte';
	import {
		backendLabel,
		checked,
		errorOf,
		membershipAction,
		rangeLabel,
		recallDirectory,
		rememberDirectory,
		schemaLabel,
		signInLabel,
		stateOf,
		type Snapshot
	} from './ad';
	import ControllerDialog from './ControllerDialog.svelte';
	import DomainDialog from './DomainDialog.svelte';
	import MappingDialog from './MappingDialog.svelte';
	import Membership from './Membership.svelte';
	import OptionsDialog from './OptionsDialog.svelte';
	import Recovery from './Recovery.svelte';
	import SignInDialog from './SignInDialog.svelte';

	let { hostname }: { hostname: string } = $props();

	type Dialog =
		| 'domain'
		| 'controller'
		| 'signin'
		| 'mapping'
		| 'options'
		| 'join'
		| 'leave'
		| 'recovery';

	const host = untrack(() => hostname);
	const remembered = recallDirectory(host);

	let snapshot = $state.raw<Snapshot | null>(remembered);
	let failed = $state(false);
	let loading = $state(false);
	let checking = $state(false);
	let switching = $state(false);
	let dialog = $state<Dialog | null>(null);
	let closed = false;
	let round = 0;

	let ad = $derived(snapshot?.ad ?? null);
	let status = $derived(snapshot?.status ?? null);
	let canModify = $derived(allowed('Sys.Modify', nodePath(hostname)));
	let samba = $derived(getEnabledServicesForHostname(hostname).includes('samba-server'));
	let operating = $derived(status?.state === 'JOINING' || status?.state === 'LEAVING');
	let standing = $derived(ad && status ? stateOf(ad, status) : null);
	let action = $derived(ad ? membershipAction(ad) : null);
	let problem = $derived(status?.error ? formatDirectoryServiceError(status.error) : '');
	let warning = $derived(
		(status?.warning ?? '')
			.replace(
				'No alternate domain controller was verified. Domain-controller redundancy is unverified.',
				''
			)
			.trim() ||
			ad?.joinWarning ||
			''
	);
	let baseBlock = $derived(
		!canModify
			? 'You can’t change directory services'
			: !snapshot
				? failed
					? 'Directory services couldn’t be loaded'
					: 'Loading…'
				: operating
					? 'Wait for the current operation to finish'
					: status?.recoveryPending
						? 'Finish the interrupted restore under Recovery first'
						: ''
	);
	let editBlock = $derived(
		baseBlock || (ad?.membershipPending ? 'Finish the interrupted membership change first' : '')
	);
	let membershipBlock = $derived.by(() => {
		if (baseBlock || !ad || !action) return baseBlock;
		if (action.kind === 'join' && !ad.domain) return 'Set up the domain first';
		if (action.kind === 'join' && !samba) return 'Turn on Samba under System › Services first';
		return '';
	});
	let checkBlock = $derived(
		baseBlock ||
			(checking ? 'Checking…' : '') ||
			(ad && !ad.enabled && ad.membershipPending !== 'join' ? 'Turn Active Directory on first' : '')
	);
	let toggleBlock = $derived(
		editBlock ||
			(switching ? 'Working…' : '') ||
			(ad && !ad.enabled && !samba ? 'Turn on Samba under System › Services first' : '')
	);
	let recoveryBlock = $derived(
		!canModify
			? 'You can’t change directory services'
			: !snapshot
				? 'Loading…'
				: operating
					? 'Wait for the current operation to finish'
					: status?.recoveryPending || (ad?.joined && !ad.membershipPending)
						? ''
						: 'Join the domain first'
	);

	async function load() {
		const mine = ++round;
		loading = true;
		try {
			const [nextAd, nextStatus, realms, keytabs] = await Promise.all([
				getActiveDirectory({ hostname: host }),
				getADStatus({ hostname: host }),
				getKerberosRealms({ hostname: host }),
				getKerberosKeytabs({ hostname: host })
			]);
			if (closed || mine !== round) return;
			snapshot = { ad: nextAd, status: nextStatus, realms, keytabs };
			failed = false;
			rememberDirectory(host, snapshot);
		} catch {
			if (!closed && mine === round) failed = true;
		} finally {
			if (!closed && mine === round) loading = false;
		}
	}

	void load();
	useInterval(() => (operating ? 3_000 : 15_000), {
		callback: () => {
			if (storage.visible) void load();
		}
	});
	onDestroy(() => (closed = true));

	async function check() {
		if (checkBlock) return;
		checking = true;
		try {
			const result = await checkADStatus({ hostname: host });
			if (closed) return;
			if (snapshot) snapshot = { ...snapshot, status: result };
			if (result.state === 'HEALTHY') {
				toast.success(`Connected to ${result.domainController || result.domain}`, {
					position: 'bottom-center'
				});
			} else if (result.error) {
				toast.error('The connection check failed', {
					description: formatDirectoryServiceError(result.error),
					position: 'bottom-center'
				});
			}
		} catch (cause) {
			if (!closed) {
				toast.error('The connection couldn’t be checked', {
					description: errorOf(cause),
					position: 'bottom-center'
				});
			}
		} finally {
			if (!closed) checking = false;
			void load();
		}
	}

	async function toggle() {
		if (toggleBlock || !ad) return;
		const enable = !ad.enabled;
		switching = true;
		try {
			const result = await setADEnabled(enable, { hostname: host });
			if (closed) return;
			if (result.status === 'error') {
				toast.error(`Active Directory couldn’t be turned ${enable ? 'on' : 'off'}`, {
					description: formatDirectoryServiceError(getAPIErrorText(result)),
					position: 'bottom-center'
				});
				return;
			}
			if (enable) await checkADStatus({ hostname: host }).catch(() => null);
			if (closed) return;
			toast.success(`Turned Active Directory ${enable ? 'on' : 'off'}`, {
				position: 'bottom-center'
			});
		} catch (cause) {
			if (!closed) {
				toast.error(`Active Directory couldn’t be turned ${enable ? 'on' : 'off'}`, {
					description: errorOf(cause),
					position: 'bottom-center'
				});
			}
		} finally {
			if (!closed) switching = false;
			void load();
		}
	}
</script>

{#snippet bar(className: string)}
	<span class="bg-muted block animate-pulse rounded-md {className}" aria-hidden="true"></span>
{/snippet}

{#snippet banner(tone: 'warning' | 'danger', icon: string, text: string)}
	<div
		class="bg-card flex items-start gap-3 rounded-lg border px-4 py-3 text-sm {tone === 'danger'
			? 'border-destructive/40'
			: 'border-amber-500/40'}"
		role={tone === 'danger' ? 'alert' : 'status'}
	>
		<span
			class="{icon} mt-0.5 size-4 shrink-0 {tone === 'danger'
				? 'text-destructive'
				: 'text-amber-600 dark:text-amber-400'}"
			aria-hidden="true"
		></span>
		<p class="min-w-0 flex-1">{text}</p>
	</div>
{/snippet}

<svelte:head><title>Active Directory · {hostname}</title></svelte:head>

<div class="@container px-4 pt-3 pb-4 md:px-5 md:pb-5">
	<header class="mb-5 flex flex-wrap items-center justify-between gap-3">
		<div class="flex min-w-0 items-center gap-3">
			<span
				class="bg-zen-highlight text-zen-highlight-foreground flex size-9 shrink-0 items-center justify-center rounded-lg"
				aria-hidden="true"><span class="icon-[carbon--directory-domain] size-5"></span></span
			>
			<div class="min-w-0">
				<Breadcrumb.Root class="min-w-0">
					<Breadcrumb.List class="flex-nowrap items-baseline gap-2 sm:gap-2">
						<Breadcrumb.Item>
							<span class="text-lg font-medium tracking-tight sm:text-xl">Directory Services</span>
						</Breadcrumb.Item>
						<Breadcrumb.Separator class="text-muted-foreground/60 self-center" />
						<Breadcrumb.Item class="min-w-0">
							<h1 class="truncate text-lg leading-7 tracking-tight sm:text-xl">
								<Breadcrumb.Page class="font-semibold">Active Directory</Breadcrumb.Page>
							</h1>
						</Breadcrumb.Item>
					</Breadcrumb.List>
				</Breadcrumb.Root>
				{#if standing && ad}
					<p class="text-muted-foreground flex min-w-0 items-center gap-2 text-sm">
						<Dot
							tone={standing.tone === 'busy' ? 'muted' : standing.tone}
							busy={standing.tone === 'busy'}
						/>
						<span class="truncate">
							{standing.label}{ad.domain ? ` · ${ad.domain}` : ''}{status && checked(status)
								? ` · Checked ${checked(status)}`
								: ''}
						</span>
					</p>
				{/if}
			</div>
		</div>
		<div class="flex items-center gap-2">
			{#if ad && (ad.joined || ad.membershipPending === 'join')}
				<BlockedButton
					label={checking ? 'Checking…' : 'Check Connection'}
					icon="icon-[lucide--activity]"
					variant="outline"
					reason={checkBlock}
					onclick={() => void check()}
				/>
			{/if}
			{#if action}
				<BlockedButton
					label={action.label}
					icon={action.icon}
					variant={action.kind === 'leave' ? 'outline' : 'default'}
					reason={membershipBlock}
					onclick={() => (dialog = action?.kind === 'leave' ? 'leave' : 'join')}
				/>
			{/if}
			<DropdownMenu.Root>
				<DropdownMenu.Trigger>
					{#snippet child({ props })}
						<Button
							variant="outline"
							size="icon"
							class="size-9"
							aria-label="More Active Directory actions"
							{...props}
						>
							<span class="icon-[lucide--ellipsis] size-4" aria-hidden="true"></span>
						</Button>
					{/snippet}
				</DropdownMenu.Trigger>
				<DropdownMenu.Content
					align="end"
					class="w-60"
					onCloseAutoFocus={(event) => {
						if (dialog) event.preventDefault();
					}}
				>
					{#if ad?.joined}
						<MenuAction
							label={ad.enabled ? 'Turn Off' : 'Turn On'}
							icon={ad.enabled ? 'icon-[lucide--pause]' : 'icon-[lucide--play]'}
							blocked={toggleBlock}
							onSelect={() => void toggle()}
						/>
					{/if}
					{#if ad?.membershipPending === 'join'}
						<MenuAction
							label="Remove Membership…"
							icon="icon-[lucide--log-out]"
							blocked={baseBlock}
							onSelect={() => (dialog = 'leave')}
						/>
					{/if}
					<MenuAction
						label="Recovery…"
						icon="icon-[lucide--archive-restore]"
						blocked={recoveryBlock}
						onSelect={() => (dialog = 'recovery')}
					/>
				</DropdownMenu.Content>
			</DropdownMenu.Root>
			<Button
				variant="outline"
				size="icon"
				class="size-9"
				disabled={loading}
				onclick={() => void load()}
				aria-label="Refresh Active Directory"
			>
				<span
					class="icon-[lucide--refresh-cw] size-4"
					class:animate-spin={loading}
					aria-hidden="true"
				></span>
			</Button>
		</div>
	</header>

	<div class="grid gap-4">
		{#if failed}
			<div
				class="bg-card flex flex-wrap items-center gap-3 rounded-lg border px-4 py-3 text-sm"
				role="status"
			>
				<span
					class="icon-[lucide--triangle-alert] size-4 shrink-0 text-amber-600 dark:text-amber-400"
					aria-hidden="true"
				></span>
				<p class="min-w-0 flex-1">
					{snapshot
						? 'Directory services couldn’t be refreshed. Showing the last known settings; changes are off until it’s back.'
						: 'Directory services couldn’t be loaded.'}
				</p>
				<Button variant="outline" size="sm" disabled={loading} onclick={() => void load()}>
					Try Again
				</Button>
			</div>
		{/if}
		{#if problem}
			{@render banner('danger', 'icon-[lucide--circle-alert]', problem)}
		{/if}
		{#if warning}
			{@render banner('warning', 'icon-[lucide--triangle-alert]', warning)}
		{/if}

		{#if ad && status && snapshot}
			{@const signIn = signInLabel(ad)}
			{@const realm = snapshot.realms.find((entry) => entry.id === ad.realmId)}
			{@const keytab = snapshot.keytabs.find((entry) => entry.id === ad.keytabId)}
			<div class="grid gap-4 @3xl:grid-cols-2">
				<Panel title="Domain" icon="icon-[carbon--directory-domain]" divided>
					{#snippet aside()}
						<EditButton
							blocked={editBlock || (ad.joined ? 'Leave the domain to change these' : '')}
							onclick={() => (dialog = 'domain')}
						/>
					{/snippet}
					<dl class="grid grid-cols-2 gap-x-6 gap-y-4">
						<Fact
							label="Domain"
							value={ad.domain || 'Not Set Up'}
							mono={Boolean(ad.domain)}
							muted={!ad.domain}
						/>
						<Fact
							label="Workgroup"
							value={ad.workgroup || 'Automatic'}
							mono={Boolean(ad.workgroup)}
							muted={!ad.workgroup}
						/>
						<Fact label="Computer Name" value={ad.computerName || '—'} mono />
						<Fact
							label="Kerberos Realm"
							value={realm?.realm ?? 'Automatic'}
							mono={Boolean(realm)}
							muted={!realm}
						/>
					</dl>
				</Panel>

				<Panel title="Domain Controller" icon="icon-[lucide--server]" divided>
					{#snippet aside()}
						<EditButton blocked={editBlock} onclick={() => (dialog = 'controller')} />
					{/snippet}
					<dl class="grid grid-cols-2 gap-x-6 gap-y-4">
						<Fact
							label="In Use"
							value={status.domainController || 'Not Checked Yet'}
							mono={Boolean(status.domainController)}
							muted={!status.domainController}
						/>
						<Fact
							label="Backup Controller"
							value={status.alternateVerified ? status.alternateController : 'None Verified'}
							mono={status.alternateVerified}
							muted={!status.alternateVerified}
						/>
						<Fact
							label="Preferred"
							value={ad.domainController || 'Automatic'}
							mono={Boolean(ad.domainController)}
							muted={!ad.domainController}
						/>
						<Fact
							label="AD Site"
							value={ad.site || status.site || 'Automatic'}
							muted={!ad.site && !status.site}
						/>
					</dl>
				</Panel>

				<Panel title="Join Sign-In" icon="icon-[lucide--key-round]" divided>
					{#snippet aside()}
						<EditButton blocked={editBlock} onclick={() => (dialog = 'signin')} />
					{/snippet}
					<dl class="grid grid-cols-2 gap-x-6 gap-y-4">
						<Fact label="Signs In With" value={signIn.label} />
						<Fact
							label={ad.keytabId ? 'Principal' : 'Username'}
							value={signIn.detail || 'Entered When Joining'}
							mono={Boolean(signIn.detail)}
							muted={!signIn.detail}
						/>
						{#if ad.keytabId}
							<Fact
								label="Keytab"
								value={keytab?.name ?? `Keytab ${ad.keytabId}`}
								class="col-span-full"
							/>
						{:else}
							<Fact
								label="Password"
								value={ad.joinPasswordConfigured ? 'Saved' : 'Asked When Joining'}
								muted={!ad.joinPasswordConfigured}
								class="col-span-full"
							/>
						{/if}
					</dl>
				</Panel>

				<Panel title="Options" icon="icon-[lucide--sliders-horizontal]" divided>
					{#snippet aside()}
						<EditButton blocked={editBlock} onclick={() => (dialog = 'options')} />
					{/snippet}
					<dl class="grid grid-cols-2 gap-x-6 gap-y-4">
						<Fact label="Short Usernames" value={ad.useDefaultDomain ? 'On' : 'Off'} />
						<Fact label="Cache Lookups" value={ad.disableCache ? 'Off' : 'On'} />
						<Fact label="Register in DNS" value={ad.skipDNSRegistration ? 'No' : 'Yes'} />
						<Fact
							label="Computer Account OU"
							value={ad.computerOU || 'Default'}
							mono={Boolean(ad.computerOU)}
							muted={!ad.computerOU}
						/>
					</dl>
				</Panel>

				<Panel
					title="Identity Mapping"
					icon="icon-[lucide--fingerprint]"
					class="@3xl:col-span-2"
					divided
				>
					{#snippet aside()}
						<EditButton blocked={editBlock} onclick={() => (dialog = 'mapping')} />
					{/snippet}
					<div class="grid gap-4">
						<dl class="grid grid-cols-2 gap-x-6 gap-y-4 @3xl:grid-cols-4">
							<Fact label="Backend" value={backendLabel(ad.idmapBackend)} />
							<Fact label="ID Range" value={rangeLabel(ad.rangeLow, ad.rangeHigh)} mono />
							{#if ad.idmapBackend === 'ad'}
								<Fact label="Schema" value={schemaLabel(ad.idmapSchema)} />
							{/if}
							{#if ad.idmapBackend === 'autorid'}
								<Fact
									label="Trusted Domains"
									value={ad.allowTrustedDomains ? 'Included Automatically' : 'Not Included'}
								/>
							{/if}
						</dl>
						{#if ad.idmapBackend !== 'autorid'}
							{#if ad.trustedDomains.length}
								<div role="table" aria-label="Trusted domains">
									<div
										role="row"
										class="text-muted-foreground grid grid-cols-3 gap-x-6 pb-1.5 text-xs @3xl:grid-cols-4"
									>
										<span role="columnheader">Trusted Domain</span>
										<span role="columnheader">Backend</span>
										<span role="columnheader" class="@3xl:col-span-2">ID Range</span>
									</div>
									<div role="rowgroup" class="divide-y border-t">
										{#each ad.trustedDomains as mapping (mapping.domain)}
											<div
												role="row"
												class="grid grid-cols-3 items-baseline gap-x-6 py-2 @3xl:grid-cols-4"
											>
												<span
													role="cell"
													class="truncate font-mono text-xs leading-5"
													title={mapping.domain}
												>
													{mapping.domain}
												</span>
												<span role="cell" class="truncate text-sm">
													{mapping.backend === 'ad'
														? `AD Attributes (${schemaLabel(mapping.schema)})`
														: 'RID'}
												</span>
												<span role="cell" class="font-mono text-xs leading-5 @3xl:col-span-2">
													{rangeLabel(mapping.rangeLow, mapping.rangeHigh)}
												</span>
											</div>
										{/each}
									</div>
								</div>
							{:else}
								<p class="text-muted-foreground text-sm">
									No trusted domains. Only accounts from {ad.domain || 'the domain'} can sign in.
								</p>
							{/if}
						{/if}
					</div>
				</Panel>
			</div>
		{:else if !failed}
			<div class="grid gap-4 @3xl:grid-cols-2" role="status">
				<span class="sr-only">Loading Active Directory</span>
				{#each ['Domain', 'Domain Controller', 'Join Sign-In', 'Options'] as title (title)}
					<Panel {title} icon="icon-[lucide--info]" divided>
						<div class="grid grid-cols-2 gap-x-6 gap-y-4">
							{#each [0, 1, 2, 3] as index (index)}
								<div class="grid gap-1.5">
									{@render bar('h-3 w-16')}
									{@render bar('h-4 w-28')}
								</div>
							{/each}
						</div>
					</Panel>
				{/each}
			</div>
		{/if}
	</div>
</div>

{#if snapshot && dialog}
	{@const current = snapshot.ad}
	{#if dialog === 'domain'}
		<DomainDialog
			hostname={host}
			ad={current}
			realms={snapshot.realms}
			onClose={() => (dialog = null)}
			onSaved={() => void load()}
		/>
	{:else if dialog === 'controller'}
		<ControllerDialog
			hostname={host}
			ad={current}
			onClose={() => (dialog = null)}
			onSaved={() => void load()}
		/>
	{:else if dialog === 'signin'}
		<SignInDialog
			hostname={host}
			ad={current}
			keytabs={snapshot.keytabs}
			onClose={() => (dialog = null)}
			onSaved={() => void load()}
		/>
	{:else if dialog === 'mapping'}
		<MappingDialog
			hostname={host}
			ad={current}
			onClose={() => (dialog = null)}
			onSaved={() => void load()}
		/>
	{:else if dialog === 'options'}
		<OptionsDialog
			hostname={host}
			ad={current}
			onClose={() => (dialog = null)}
			onSaved={() => void load()}
		/>
	{:else if dialog === 'join' || dialog === 'leave'}
		<Membership
			hostname={host}
			ad={current}
			leave={dialog === 'leave'}
			onClose={() => (dialog = null)}
			onDone={() => void load()}
		/>
	{:else if dialog === 'recovery'}
		<Recovery
			hostname={host}
			ad={current}
			onClose={() => (dialog = null)}
			onDone={() => void load()}
		/>
	{/if}
{/if}
