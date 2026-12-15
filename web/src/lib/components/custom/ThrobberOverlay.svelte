<script lang="ts">
	import { fade } from 'svelte/transition';
	import Throbber from './Throbber.svelte';

	$effect(() => {
		document.documentElement.classList.add('throbbing');
		return () => document.documentElement.classList.remove('throbbing');
	});
</script>

<div class="bg-background fixed inset-0 z-10001" transition:fade={{ duration: 300 }} role="status">
	<Throbber />
	<span class="sr-only">Loading</span>
</div>
