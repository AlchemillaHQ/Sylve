<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { page } from '$app/state';
	import { languageArr, storage } from '$lib';
	import { getJWTClaims, logOut } from '$lib/api/auth';
	import TwoFactor from '$lib/components/custom/Authentication/TwoFactor.svelte';
	import ChangePassword from '$lib/components/custom/Authentication/ChangePassword.svelte';
	import TaskActivity from '$lib/components/custom/Task/Activity.svelte';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu/index.js';
	import * as Sidebar from '$lib/components/ui/sidebar/index.js';
	import { isDemoMode } from '$lib/demo/runtime';
	import { reload } from '$lib/stores/api.svelte';
	import { setInterface, toggleHighContrast, ui } from '$lib/stores/interface.svelte';
	import { resolveNodeHostname } from '$lib/utils/enabled-services';
	import { mode, toggleMode } from 'mode-watcher';
	import { watch } from 'runed';
	import { loadLocale } from 'wuchale/load-utils';
	import Alerts from './Alerts.svelte';
	import { cluster, loadCluster } from './cluster.svelte';
	import NodeSwitcher from './NodeSwitcher.svelte';
	import { isDatacenterScope } from './sitemap';

	const claims = getJWTClaims()?.custom_claims;
	const username = claims?.username;
	const hasSylvePassword = ['sylve', 'sylve-passkey'].includes(claims?.authType ?? '');
	let node = $derived(
		resolveNodeHostname(page.url.pathname) || storage.hostname || storage.localHostname || ''
	);
	let datacenter = $derived(isDatacenterScope(page.url.pathname));
	let languages = $state(false);
	let picked = false;
	let twoFactorOpen = $state(false);
	let passwordOpen = $state(false);

	void loadCluster();
	watch(
		() => reload.datacenterDetailsPulse,
		() => void loadCluster(),
		{ lazy: true }
	);
</script>

<header class="bg-card flex h-14 shrink-0 items-center gap-2 border-b px-3 md:px-4">
	<Sidebar.Trigger class="size-8 shrink-0" />
	<span class="bg-border mx-1 h-5 w-px shrink-0" aria-hidden="true"></span>
	<NodeSwitcher {node} {datacenter} />

	<div class="ml-auto flex items-center gap-1">
		<TaskActivity hostname={node} clustered={cluster.enabled}>
			{#snippet trigger({ open, expanded, active, failed, label })}
				<Button
					variant="ghost"
					size="icon"
					class="relative"
					aria-label={label}
					aria-haspopup="dialog"
					aria-expanded={expanded}
					onclick={open}
				>
					<span
						class="{failed
							? 'icon-[lucide--circle-alert] text-destructive'
							: active > 0
								? 'icon-[lucide--loader-circle] animate-spin motion-reduce:animate-none'
								: 'icon-[lucide--clock]'} size-5"
						aria-hidden="true"
					></span>
					{#if active > 0}
						<span
							class="bg-primary text-primary-foreground absolute top-1 right-1 flex h-4 min-w-4 items-center justify-center rounded-full px-1 text-[10px] font-medium"
						>
							{active > 99 ? '99+' : active}
						</span>
					{/if}
				</Button>
			{/snippet}
		</TaskActivity>
		<Alerts />

		<DropdownMenu.Root>
			<DropdownMenu.Trigger>
				{#snippet child({ props })}
					<Button variant="ghost" class="h-9 gap-2 px-2" {...props}>
						<span class="icon-[lucide--user] size-4"></span>
						<span class="hidden max-w-40 truncate sm:inline">{username}</span>
						<span class="icon-[lucide--chevron-down] text-muted-foreground size-4"></span>
						<span class="sr-only">Account</span>
					</Button>
				{/snippet}
			</DropdownMenu.Trigger>
			<DropdownMenu.Content class="w-56" align="end">
				{#if !isDemoMode}
					<DropdownMenu.Item class="cursor-pointer" onclick={() => (twoFactorOpen = true)}>
						<span class="icon-[lucide--shield-check] size-4"></span>
						<span>2FA</span>
					</DropdownMenu.Item>
				{/if}

				<DropdownMenu.Sub
					bind:open={
						() => languages,
						(value) => {
							if (value && !picked) return;
							picked = false;
							languages = value;
						}
					}
				>
					<DropdownMenu.SubTrigger class="cursor-pointer" onclick={() => (picked = true)}>
						<span class="icon-[lucide--languages] size-4"></span>
						<span>Language</span>
					</DropdownMenu.SubTrigger>
					<DropdownMenu.SubContent class="w-48">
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
					</DropdownMenu.SubContent>
				</DropdownMenu.Sub>

				{#if hasSylvePassword}
					<DropdownMenu.Item class="cursor-pointer" onclick={() => (passwordOpen = true)}>
						<span class="icon-[lucide--key-round] size-4"></span>
						<span>Password</span>
					</DropdownMenu.Item>
				{/if}

				<DropdownMenu.Item class="cursor-pointer" onclick={toggleMode}>
					<span class="icon-[lucide--sun-moon] size-4"></span>
					<span>Color Theme</span>
					<span class="text-muted-foreground ml-auto text-xs">
						{#if mode.current === 'dark'}Dark{:else}Light{/if}
					</span>
				</DropdownMenu.Item>

				<DropdownMenu.Item class="cursor-pointer" onclick={toggleHighContrast}>
					<span class="icon-[lucide--contrast] size-4"></span>
					<span>High Contrast</span>
					<span class="text-muted-foreground ml-auto text-xs">
						{ui.highContrast ? 'On' : 'Off'}
					</span>
				</DropdownMenu.Item>

				<DropdownMenu.Item class="cursor-pointer" onclick={() => setInterface('classic')}>
					<span class="icon-[lucide--arrow-left-right] size-4"></span>
					<span>Commander Mode</span>
				</DropdownMenu.Item>

				{#if !isDemoMode}
					<DropdownMenu.Separator />
					<DropdownMenu.Item class="cursor-pointer" onclick={() => logOut()}>
						<span class="icon-[lucide--log-out] size-4"></span>
						<span>Log Out</span>
					</DropdownMenu.Item>
				{/if}
			</DropdownMenu.Content>
		</DropdownMenu.Root>
	</div>
</header>

{#if twoFactorOpen}
	<TwoFactor onClose={() => (twoFactorOpen = false)} />
{/if}

{#if passwordOpen}
	<ChangePassword onClose={() => (passwordOpen = false)} />
{/if}
