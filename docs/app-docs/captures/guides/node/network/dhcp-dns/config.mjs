// Captures for /guides/node/network/dhcp-dns/config/.
//
// Use a node whose DHCP settings match the page's example: the LAN switch on,
// domain lan, Expand Hosts on, and upstream servers 1.1.1.1, 1.0.0.1 and
// 8.8.8.8. Nothing is saved.
//
//   npm run capture -- guides/node/network/dhcp-dns/config --mode zen

/** @type {import('../../../../../scripts/capture/types').CaptureScript} */
export default {
    shots: [
        {
            name: 'settings',
            modes: ['zen'],
            path: '/{node}/network/dhcp/config',
            waitFor: 'input[id$="-domain"]',
        },
    ],
};
