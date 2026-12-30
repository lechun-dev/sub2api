import overview from './overview'
import clientAccess from './clientAccess'
import channels from './channels'
import accounts from './accounts'
import resources from './resources'
import ops from './ops'
import settings from './settings'
import audit from './audit'
import promptAudit from './promptAudit'
import plugins from './plugins'
import keyIssuance from './keyIssuance'
import openRouterVideo from './openRouterVideo'

export default {
  ...clientAccess,
  ...overview,
  ...channels,
  ...accounts,
  ...resources,
  ...ops,
  ...settings,
  ...audit,
  ...promptAudit,
  ...plugins,
  ...keyIssuance,
  ...openRouterVideo,
}
