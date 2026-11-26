import {createRoot} from 'react-dom/client';
import {CoreWorkspace, configureCorePlatform} from '@fpl/core-ui';
import '@fpl/core-ui/style.css';
configureCorePlatform({apiPrefix: '/v1/core', routePrefix: '/core', csrfCookie: 'dsh_visual_workshop_csrf', brandAsset: '/app-icon.svg', product: {name: '视觉创作工坊', projectsUrl: '/apps/visual-workshop'}});
createRoot(document.getElementById('root')!).render(<CoreWorkspace />);
