<script lang="ts">
	import { storage } from '$lib';
	import { getDetails } from '$lib/api/cluster/cluster';
	import TreeView from '$lib/components/custom/TreeView.svelte';
	import NotificationBell from '$lib/components/custom/Notifications/Bell.svelte';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Resizable from '$lib/components/ui/resizable';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import { reload } from '$lib/stores/api.svelte';
	import { visibleItems, type Need } from '$lib/stores/permissions.svelte';
	import type { ClusterDetails } from '$lib/types/cluster/cluster';
	import { isAPIResponse } from '$lib/utils/http';
	import { resource, watch } from 'runed';

	interface NodeItem {
		label: string;
		icon: string;
		href?: string;
		children?: NodeItem[];
		need?: Need;
	}

	let clusterDetails = resource(
		() => 'cluster-details-layout',
		async () => {
			const res = await getDetails();
			if (isAPIResponse(res)) {
				return null;
			}
			return res;
		},
		{ initialValue: null as ClusterDetails | null }
	);

	watch(
		() => reload.datacenterDetailsPulse,
		() => void clusterDetails.refetch(),
		{ lazy: true }
	);

	let clusterEnabled = $derived(clusterDetails.current?.cluster?.enabled === true);

	let nodeItems: NodeItem[] = $derived.by(() => {
		const audit: Need = ['Sys.Audit', '/'];
		const auditAccess: Need = ['Sys.Audit', '/access'];
		const items: NodeItem[] = [
			{
				label: 'Summary',
				icon: 'basil--document-outline',
				href: '/datacenter/summary'
			},
			{
				label: 'Notes',
				icon: 'mdi--notes',
				href: '/datacenter/notes',
				need: audit
			},
			{
				label: 'Cluster',
				icon: 'carbon--assembly-cluster',
				href: '/datacenter/cluster',
				need: audit
			},
			{
				label: 'Backups',
				icon: 'mdi--backup-restore',
				need: audit,
				children: [
					{
						label: 'Targets',
						icon: 'mdi--server-network',
						href: '/datacenter/backups/targets'
					},
					{
						label: 'Jobs',
						icon: 'mdi--calendar-sync',
						href: '/datacenter/backups/jobs'
					},
					{
						label: 'Events',
						icon: 'mdi--history',
						href: '/datacenter/backups/events'
					}
				]
			},
			// {
			// 	label: 'Storage',
			// 	icon: 'mdi--storage',
			// 	href: '/datacenter/storage'
			// }
			{
				label: 'Permissions',
				icon: 'mdi--shield-account',
				children: [
					{
						label: 'Users',
						icon: 'mdi--account',
						href: '/datacenter/permissions/users',
						need: ['User.Modify', '/access']
					},
					{
						label: 'Groups',
						icon: 'mdi--account-multiple',
						href: '/datacenter/permissions/groups',
						need: auditAccess
					},
					{
						label: 'Grants',
						icon: 'mdi--account-key',
						href: '/datacenter/permissions/grants',
						need: auditAccess
					},
					{
						label: 'Roles',
						icon: 'mdi--card-account-details-outline',
						href: '/datacenter/permissions/roles',
						need: auditAccess
					},
					{
						label: 'Realms',
						icon: 'mdi--login-variant',
						href: '/datacenter/permissions/realms',
						need: auditAccess
					}
				]
			}
		];

		if (clusterEnabled) {
			items.push({
				label: 'Replication',
				icon: 'carbon--ibm-data-replication',
				need: audit,
				children: [
					{
						label: 'Policies',
						icon: 'mdi--clipboard-list-outline',
						href: '/datacenter/replication/policies'
					},
					{
						label: 'Events',
						icon: 'mdi--history',
						href: '/datacenter/replication/events'
					}
				]
			});
		}

		return visibleItems(items);
	});

	interface Props {
		children?: import('svelte').Snippet;
	}

	let { children }: Props = $props();

	let hasInitialized = false;

	function emitResize() {
		if (hasInitialized) {
			storage.windowSize = (storage.windowSize ?? 0) + 1;
		} else {
			hasInitialized = true;
		}
	}
</script>

<div class="flex h-full w-full flex-col">
	<div class="flex h-10 w-full items-center justify-between border-b p-2">
		<span>Data Center</span>
		<div class="flex items-center gap-2">
			<NotificationBell />
			<Button
				size="sm"
				class="h-6"
				onclick={() => window.open('https://sylve.io/docs', '_blank')}
				title="Documentation"
			>
				<div class="flex items-center">
					<span class="icon-[lucide--circle-help] mr-2 h-5 w-5"></span>
					<span>Help</span>
				</div>
			</Button>
			<Button
				size="sm"
				class="h-6"
				onclick={() => {
					storage.openAbout = true;
				}}
				title="Sponsor"
			>
				<div class="flex items-center">
					<span class="icon-[mdi--heart] h-5 w-5"></span>
				</div>
			</Button>
		</div>
	</div>

	<Resizable.PaneGroup
		direction="horizontal"
		class="h-full w-full"
		id="main-pane-auto"
		autoSaveId="main-pane-auto-save"
		onLayoutChange={emitResize}
	>
		<!-- A lone Summary is the lock page for users without datacenter access; no menu for that. -->
		{#if nodeItems.length > 1}
			<Resizable.Pane defaultSize={15} order={1}>
				<div class="h-full px-1.5">
					<nav aria-label="Difuse-sidebar" class="menu thin-scrollbar h-full min-h-0 w-full">
						<ul class="h-full min-h-0">
							<ScrollArea
								orientation="both"
								class="h-full w-full"
								scrollbarXClasses="hidden"
								scrollbarYClasses="hidden"
								fade
							>
								{#each nodeItems as item (item.href ?? item.icon)}
									<TreeView {item} />
								{/each}
							</ScrollArea>
						</ul>
					</nav>
				</div>
			</Resizable.Pane>

			<Resizable.Handle withHandle gripPreferenceKey="main-navigation" />
		{/if}

		<Resizable.Pane order={2}>
			<div class="h-full overflow-auto">
				{@render children?.()}
			</div>
		</Resizable.Pane>
	</Resizable.PaneGroup>
</div>
