// Exercise sensors-live.js exactly as served. Only the receiver responses are synthetic.
const data = {
  today: '2026-12-28', sensorTypes: [],
  nodes: ['node-01', 'node-02'].map(id => ({
    id, bed: 'A-1', block: 'A', status: 'online', crop: 'spinach', cropLabel: 'ほうれん草',
    sensors: [], values: {}, time: '10:00:00'
  }))
};
export const receiverData = {
  contentType: 'text/javascript',
  body: 'window.TANOKAMI_DATA = ' + JSON.stringify(data) + ';'
};
