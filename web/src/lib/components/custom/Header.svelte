<script lang="ts">
	import { page } from '$app/state';
	import { getJWTClaims, logOut } from '$lib/api/auth';
	import TwoFactor from '$lib/components/custom/Authentication/TwoFactor.svelte';
	import ChangePassword from '$lib/components/custom/Authentication/ChangePassword.svelte';
	import ReplicationActivity from '$lib/components/custom/DataCenter/Replication/Activity.svelte';
	import TaskActivity from '$lib/components/custom/Task/Activity.svelte';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Sheet from '$lib/components/ui/sheet/index.js';
	import { mode, toggleMode } from 'mode-watcher';
	import CreateJail from './Jail/Create/CreateJail.svelte';
	import CreateVM from './VM/Create/CreateVM.svelte';
	import CreateContainer from './Container/Create.svelte';
	import { storage, languageArr } from '$lib';
	import { getEnabledServicesForHostname, resolveNodeHostname } from '$lib/utils/enabled-services';
	import { loadLocale } from 'wuchale/load-utils';
	import { getBasicInfo } from '$lib/api/info/basic';
	import { resource } from 'runed';
	import { isDemoMode } from '$lib/demo/runtime';
	import { allowed } from '$lib/stores/permissions.svelte';
	import { setInterface, toggleHighContrast, ui } from '$lib/stores/interface.svelte';
	import type { ActiveLifecycleGuest } from '$lib/types/task/lifecycle';

	interface Props {
		clustered?: boolean;
		onActiveGuestsChange?: (activeGuests: ActiveLifecycleGuest[]) => void;
	}

	let { clustered = false, onActiveGuestsChange }: Props = $props();

	let options = {
		createVM: {
			open: false,
			minimize: false
		},
		createJail: {
			open: false,
			minimize: false,
			taskId: 0,
			taskHostname: ''
		}
	};

	let properties = $state(options);
	let jwt = $state(getJWTClaims());
	let mobileMenuOpen = $state(false);
	let twoFactorOpen = $state(false);
	let passwordOpen = $state(false);
	let hasSylvePassword = $derived(
		['sylve', 'sylve-passkey'].includes(jwt?.custom_claims.authType ?? '')
	);

	let activeNode = $derived(
		resolveNodeHostname(page.url.pathname) || storage.localHostname || storage.hostname || ''
	);
	let activeServices = $derived(
		activeNode ? getEnabledServicesForHostname(activeNode) : storage.enabledServices || []
	);
	let virtualizationEnabled = $derived(
		activeServices.includes('virtualization') && allowed('Guest.Allocate', '/vm/*')
	);
	let jailEnabled = $derived(
		activeServices.includes('jails') && allowed('Guest.Allocate', '/jail/*')
	);
	let containersEnabled = $derived(
		activeServices.includes('containers') && allowed('Guest.Allocate', '/container/*')
	);
	let createContainerOpen = $state(false);

	let basicInfo = resource(
		() => 'basic-info',
		async () => {
			const result = await getBasicInfo();
			return result;
		}
	);

	let devFSDisabled = $derived(basicInfo.current?.devFSDisabled ?? false);

	function openCreateVM() {
		properties.createVM.open = true;
		properties.createVM.minimize = false;
	}

	function openCreateJail() {
		if (!properties.createJail.minimize) {
			properties.createJail.taskId = 0;
			properties.createJail.taskHostname = '';
		}
		properties.createJail.open = true;
		properties.createJail.minimize = false;
	}
</script>

<header
	class="bg-background sticky top-0 z-40 flex h-14 items-center gap-3 border-x border-b px-2 md:h-[4vh]"
>
	<div class="flex items-center lg:hidden">
		<Sheet.Root bind:open={mobileMenuOpen}>
			<Sheet.Trigger class="flex items-center">
				<Button variant="outline" size="icon" class="h-8 w-8 shrink-0">
					<span class="icon-[material-symbols--menu-rounded] h-6 w-6"></span>
					<span class="sr-only">Toggle navigation menu</span>
				</Button>
			</Sheet.Trigger>
			<Sheet.Content side="left" class="w-[86%] p-0 sm:max-w-sm">
				<!-- mobile view -->
				<div class="flex h-full flex-col">
					<div class="border-b px-5 py-4">
						<div class="flex items-center gap-3">
							{#if mode.current === 'dark'}
								<img src="/logo/white.svg" alt="Sylve Logo" class="h-6 w-auto max-w-25" />
							{:else}
								<img src="/logo/black.svg" alt="Sylve Logo" class="h-6 w-auto max-w-25" />
							{/if}
							<div class="flex flex-col">
								<!-- @wc-ignore -->
								<p class="font-normal tracking-[.35em]">SYLVE</p>
								<p class="text-muted-foreground text-xs">Quick actions</p>
							</div>
						</div>
					</div>

					<nav class="flex flex-1 flex-col gap-2 px-4 py-4 text-sm">
						<p class="text-muted-foreground text-xs font-semibold uppercase tracking-wide">
							Create
						</p>

						{#if virtualizationEnabled}
							<Button
								variant="outline"
								class="relative h-10 w-full justify-start gap-2"
								onclick={() => {
									openCreateVM();
									mobileMenuOpen = false;
								}}
							>
								<span class="icon-[material-symbols--monitor-outline-rounded] h-4 w-4"></span>
								<span>Create VM</span>

								{#if properties.createVM.minimize}
									<span
										class="absolute right-2 h-3 w-3 rounded-full border border-white bg-yellow-400"
										title="VM creation form minimized"
									></span>
								{/if}
							</Button>
						{/if}

						{#if jailEnabled}
							<Button
								variant="outline"
								class="relative h-10 w-full justify-start gap-2"
								onclick={() => {
									openCreateJail();
									mobileMenuOpen = false;
								}}
							>
								<span class="icon-[hugeicons--prison] h-4 w-4"></span>
								<span>Create Jail</span>

								{#if properties.createJail.minimize}
									<span
										class="absolute right-2 h-3 w-3 rounded-full border border-white bg-yellow-400"
										title="Jail creation form minimized"
									></span>
								{/if}
							</Button>
						{/if}

						{#if containersEnabled}
							<Button
								variant="outline"
								class="h-10 w-full justify-start gap-2"
								onclick={() => {
									createContainerOpen = true;
									mobileMenuOpen = false;
								}}
							>
								<span class="icon-[lucide--container] h-4 w-4"></span>
								<span>Create Container</span>
							</Button>
						{/if}

						{#if !virtualizationEnabled && !jailEnabled && !containersEnabled}
							<p class="text-muted-foreground rounded-md border border-dashed px-3 py-2 text-sm">
								No create actions are available.
							</p>
						{/if}
					</nav>
				</div>
			</Sheet.Content>
		</Sheet.Root>
	</div>

	<div class="flex items-center space-x-2 lg:hidden">
		{#if mode.current === 'dark'}
			<img src="/logo/white.svg" alt="Sylve Logo" class="h-6 w-auto max-w-25" />
		{:else}
			<img src="/logo/black.svg" alt="Sylve Logo" class="h-6 w-auto max-w-25" />
		{/if}
		<!-- @wc-ignore -->
		<p class="text-sm font-normal tracking-[.35em]">SYLVE</p>
	</div>

	<nav
		class="hidden flex-col gap-2 text-lg font-medium md:items-center md:gap-2 md:text-sm lg:flex lg:flex-row lg:gap-4"
	>
		<div class="flex items-center space-x-2">
			{#if mode.current === 'dark'}
				<img src="/logo/white.svg" alt="Sylve Logo" class="h-6 w-auto max-w-25" />
			{:else}
				<img src="/logo/black.svg" alt="Sylve Logo" class="h-6 w-auto max-w-25" />
			{/if}
			<!-- @wc-ignore -->
			<p class="font-normal tracking-[.45em]">SYLVE</p>
		</div>
	</nav>
	<div class="flex w-full items-center justify-end gap-2 md:ml-auto">
		<TaskActivity hostname={activeNode} {clustered} {onActiveGuestsChange} />

		<div class="hidden lg:contents">
			{#if clustered && allowed('Sys.Audit', '/')}
				<ReplicationActivity />
			{/if}

			{#if virtualizationEnabled}
				<Button class="relative h-6" size="sm" onclick={openCreateVM}>
					<div class="flex items-center gap-2">
						<span class="icon-[material-symbols--monitor-outline-rounded] h-4 w-4"></span>
						<span>Create VM</span>
					</div>

					{#if properties.createVM.minimize}
						<span
							class="absolute -right-1 -top-0.5 h-3 w-3 rounded-full border border-white bg-yellow-400"
							title="VM creation form minimized"
						></span>
					{/if}
				</Button>
			{/if}

			{#if jailEnabled}
				<Button class="relative h-6" size="sm" onclick={openCreateJail}>
					<div class="flex items-center gap-2">
						<span class="icon-[hugeicons--prison] h-4 w-4"></span>
						<span>Create Jail</span>
					</div>

					{#if properties.createJail.minimize}
						<span
							class="absolute -right-1 -top-0.5 h-3 w-3 rounded-full border border-white bg-yellow-400"
							title="Jail creation form minimized"
						></span>
					{/if}
				</Button>
			{/if}

			{#if containersEnabled}
				<Button class="h-6" size="sm" onclick={() => (createContainerOpen = true)}>
					<div class="flex items-center gap-2">
						<span class="icon-[lucide--container] h-4 w-4"></span>
						<span>Create Container</span>
					</div>
				</Button>
			{/if}
		</div>

		{#if properties.createVM.open || properties.createVM.minimize}
			<CreateVM bind:open={properties.createVM.open} bind:minimize={properties.createVM.minimize} />
		{/if}

		{#if properties.createJail.open || properties.createJail.minimize}
			<CreateJail
				bind:open={properties.createJail.open}
				bind:minimize={properties.createJail.minimize}
				bind:taskId={properties.createJail.taskId}
				bind:taskHostname={properties.createJail.taskHostname}
				{devFSDisabled}
			/>
		{/if}

		{#if containersEnabled}
			<CreateContainer bind:open={createContainerOpen} />
		{/if}

		<div class="flex items-center">
			<DropdownMenu.Root>
				<DropdownMenu.Trigger class="flex items-center">
					<Button variant="outline" size="sm" class="relative h-6">
						<div class="flex items-center gap-2">
							<span class="icon-[mdi--user] h-4 w-4"></span>

							<span class="hidden sm:inline">{jwt?.custom_claims.username}</span>
							<span class="icon-[famicons--chevron-down] h-4 w-4"></span>
						</div>
						<span class="sr-only">Toggle user menu</span></Button
					>
				</DropdownMenu.Trigger>
				<DropdownMenu.Content class="w-56">
					<DropdownMenu.Group>
						{#if !isDemoMode}
							<DropdownMenu.Item class="cursor-pointer" onclick={() => (twoFactorOpen = true)}>
								<span class="icon-[mdi--shield-key] mr-2 h-4 w-4"></span>
								<span>2FA</span>
							</DropdownMenu.Item>
						{/if}

						<DropdownMenu.Sub>
							<DropdownMenu.Root>
								<DropdownMenu.Trigger
									class="hover:bg-accent flex w-full cursor-pointer items-center rounded-sm px-2 py-1.5 text-left text-sm"
								>
									<span class="icon-[meteor-icons--language] mr-4 h-4 w-4"></span>
									Language
								</DropdownMenu.Trigger>
								<DropdownMenu.Content class="w-48">
									<DropdownMenu.Group>
										{#each languageArr as { value, label } (value)}
											<DropdownMenu.CheckboxItem
												class="cursor-pointer"
												checked={storage.language === value}
												onclick={() => {
													storage.language = value;
													loadLocale(value);
												}}
											>
												{label}
											</DropdownMenu.CheckboxItem>
										{/each}
									</DropdownMenu.Group>
								</DropdownMenu.Content>
							</DropdownMenu.Root></DropdownMenu.Sub
						>

						{#if hasSylvePassword}
							<DropdownMenu.Item class="cursor-pointer" onclick={() => (passwordOpen = true)}>
								<span class="icon-[mdi--key] mr-2 h-4 w-4"></span>
								<span>Password</span>
							</DropdownMenu.Item>
						{/if}

						<DropdownMenu.Item class="cursor-pointer" onclick={() => setInterface('zen')}>
							<span class="icon-[lucide--arrow-left-right] mr-2 h-4 w-4"></span>
							<span>Zen Mode</span>
						</DropdownMenu.Item>

						<DropdownMenu.Item class="cursor-pointer" onclick={toggleMode}>
							<span class="icon-[mdi--palette] mr-2 h-4 w-4"></span>
							<span>Color Theme</span>
						</DropdownMenu.Item>

						<DropdownMenu.Item class="cursor-pointer" onclick={toggleHighContrast}>
							<span class="icon-[mdi--contrast-box] mr-2 h-4 w-4"></span>
							<span>High Contrast</span>
							<span class="text-muted-foreground ml-auto text-xs">
								{ui.highContrast ? 'On' : 'Off'}
							</span>
						</DropdownMenu.Item>
					</DropdownMenu.Group>

					{#if !isDemoMode}
						<DropdownMenu.Separator />
						<DropdownMenu.Item class="cursor-pointer" onclick={() => logOut()}>
							<span class="icon-[ic--twotone-logout] mr-2 h-4 w-4"></span>
							<span>Log Out</span>
						</DropdownMenu.Item>
					{/if}
				</DropdownMenu.Content>
			</DropdownMenu.Root>
		</div>
	</div>
</header>

{#if twoFactorOpen}
	<TwoFactor onClose={() => (twoFactorOpen = false)} />
{/if}

{#if passwordOpen}
	<ChangePassword onClose={() => (passwordOpen = false)} />
{/if}
