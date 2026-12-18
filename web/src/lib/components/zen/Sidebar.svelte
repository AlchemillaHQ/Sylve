<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { afterNavigate } from '$app/navigation';
	import { page } from '$app/state';
	import { storage } from '$lib';
	import SylveIcon from '$lib/components/custom/SylveIcon.svelte';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import * as Sidebar from '$lib/components/ui/sidebar/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import { setInterface } from '$lib/stores/interface.svelte';
	import { isSuperuser, nodePath, visibleItems } from '$lib/stores/permissions.svelte';
	import { getEnabledServicesForHostname, resolveNodeHostname } from '$lib/utils/enabled-services';
	import Navigation from './Navigation.svelte';
	import { getDatacenterNavigation, getNodeNavigation, isDatacenterScope } from './sitemap';

	const sidebar = Sidebar.useSidebar();
	const footerButton =
		'text-sidebar-foreground hover:bg-sidebar-accent hover:text-sidebar-accent-foreground focus-visible:ring-sidebar-ring flex h-9 items-center justify-center rounded-lg focus-visible:ring-2 focus-visible:outline-none group-data-[collapsible=icon]:size-8';
	const footer: { label: string; icon: string; href?: string; onclick?: () => void }[] = [
		{ label: 'Documentation', icon: 'icon-[lucide--book-open]', href: 'https://sylve.io/docs' },
		{ label: 'About', icon: 'icon-[lucide--heart]', onclick: () => (storage.openAbout = true) },
		{
			label: 'Commander Mode',
			icon: 'icon-[lucide--arrow-left-right]',
			onclick: () => setInterface('classic')
		}
	];

	let node = $derived(
		resolveNodeHostname(page.url.pathname) || storage.hostname || storage.localHostname || ''
	);
	let datacenter = $derived(isDatacenterScope(page.url.pathname));
	let items = $derived.by(() => {
		if (datacenter) return visibleItems(getDatacenterNavigation());
		const services = getEnabledServicesForHostname(node);
		return visibleItems(
			getNodeNavigation(
				node,
				nodePath(node),
				isSuperuser(),
				services.includes('samba-server'),
				services.includes('nfs'),
				services.includes('iscsi'),
				services.includes('dhcp-server'),
				services.includes('mdns'),
				services.includes('guard')
			)
		);
	});

	afterNavigate(() => sidebar.setOpenMobile(false));
</script>

<Sidebar.Root collapsible="icon">
	<Sidebar.Header class="h-14 justify-center border-b px-3 py-0">
		<a
			href={datacenter ? '/datacenter/summary' : `/${node}/summary`}
			class="flex h-9 items-center justify-center gap-3 rounded-lg px-2"
			aria-label="Sylve home"
		>
			<span class="flex size-7 shrink-0 items-center justify-center">
				<SylveIcon class="size-7 shrink-0" />
			</span>
			<!-- @wc-ignore -->
			<span class="text-lg font-medium tracking-[.3em] group-data-[collapsible=icon]:hidden"
				>SYLVE</span
			>
		</a>
	</Sidebar.Header>

	<Sidebar.Content class="overflow-hidden">
		<ScrollArea
			class="h-full min-h-0 w-full flex-1"
			fade
			fadeClasses="from-sidebar"
			scrollbarYClasses="hidden"
			viewportProps={{
				class: 'overscroll-contain',
				role: 'region',
				'aria-label': 'Sidebar navigation',
				tabindex: 0
			}}
		>
			<Sidebar.Group class="p-3">
				<Navigation
					{items}
					pathname={page.url.pathname}
					label={datacenter ? 'Data Center navigation' : 'Node navigation'}
				/>
			</Sidebar.Group>
		</ScrollArea>
	</Sidebar.Content>

	<Sidebar.Footer class="border-t p-3 group-data-[collapsible=icon]:px-2">
		<nav
			aria-label="Sylve"
			class="grid grid-cols-3 gap-1 group-data-[collapsible=icon]:grid-cols-1"
		>
			{#each footer as item (item.label)}
				<Tooltip.Root delayDuration={300} ignoreNonKeyboardFocus>
					<Tooltip.Trigger>
						{#snippet child({ props })}
							{#if item.href}
								<a
									{...props}
									href={item.href}
									target="_blank"
									rel="noreferrer"
									aria-label={item.label}
									class={footerButton}
								>
									<span class="{item.icon} size-4" aria-hidden="true"></span>
								</a>
							{:else}
								<button
									{...props}
									type="button"
									aria-label={item.label}
									class={footerButton}
									onclick={item.onclick}
								>
									<span class="{item.icon} size-4" aria-hidden="true"></span>
								</button>
							{/if}
						{/snippet}
					</Tooltip.Trigger>
					<Tooltip.Content
						side={sidebar.state === 'collapsed' && !sidebar.isMobile ? 'right' : 'top'}
						sideOffset={6}
					>
						{item.label}
					</Tooltip.Content>
				</Tooltip.Root>
			{/each}
		</nav>
	</Sidebar.Footer>

	<Sidebar.Rail class="hover:after:bg-transparent" />
</Sidebar.Root>
