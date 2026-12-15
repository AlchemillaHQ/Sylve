<script lang="ts">
	import { resetFirewallStates } from '$lib/api/network/firewall';
	import AlertDialog from '$lib/components/custom/Dialog/Alert.svelte';
	import SpanWithIcon from '$lib/components/custom/SpanWithIcon.svelte';
	import Button from '$lib/components/ui/button/button.svelte';
	import { getEnabledServicesForHostname } from '$lib/utils/enabled-services';
	import { handleAPIError, isAPIResponse } from '$lib/utils/http';
	import {
		RESET_CONNECTIONS_HELP,
		RESET_CONNECTIONS_WARNING,
		resetConnectionsError
	} from '$lib/utils/network/firewall-states';
	import { toast } from 'svelte-sonner';

	let firewallOn = $derived(getEnabledServicesForHostname(null).includes('firewall'));
	let open = $state(false);
	let resetting = $state(false);

	async function confirm() {
		if (resetting) return;
		resetting = true;
		try {
			const result = await resetFirewallStates();
			if (isAPIResponse(result)) {
				handleAPIError(result);
				toast.error(resetConnectionsError(result), { position: 'bottom-center' });
				return;
			}
			toast.success('Connections reset', { position: 'bottom-center' });
			open = false;
		} finally {
			resetting = false;
		}
	}
</script>

{#if firewallOn}
	<Button
		onclick={() => (open = true)}
		size="sm"
		variant="outline"
		class="h-8"
		disabled={resetting}
	>
		<SpanWithIcon
			icon="icon-[mdi--lan-disconnect]"
			size="h-4 w-4"
			gap="gap-2"
			title="Reset Connections"
		/>
	</Button>

	<AlertDialog
		{open}
		title="Reset Connections?"
		description={RESET_CONNECTIONS_HELP}
		confirmLabel="Reset Connections"
		loadingLabel="Resetting..."
		loading={resetting}
		keepOpenOnConfirm={true}
		actions={{
			onConfirm: confirm,
			onCancel: () => (open = false)
		}}
	>
		<div
			class="border-amber-500/30 bg-amber-500/5 text-amber-600 dark:text-amber-400 flex items-start gap-2 rounded-md border px-3 py-2 text-sm"
		>
			<span class="icon-[mdi--alert-circle-outline] mt-0.5 h-4 w-4 shrink-0"></span>
			<span>{RESET_CONNECTIONS_WARNING}</span>
		</div>
	</AlertDialog>
{/if}
