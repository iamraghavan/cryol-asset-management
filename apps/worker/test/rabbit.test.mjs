import { test } from 'node:test'
import assert from 'node:assert/strict'
import { EventEmitter } from 'node:events'
import { createRabbitWorker } from '../src/rabbit.mjs'

const instanceID = '11111111-1111-4111-8111-111111111111'
const organization = { id: '22222222-2222-4222-8222-222222222222', slug: 'default' }
const event = '33333333-3333-4333-8333-333333333333'
function fixture({ confirmationFails = false, processingFails = false } = {}) {
 const events=[]; let receive
 const channel=new EventEmitter()
 Object.assign(channel, { assertQueue:async()=>{}, prefetch:async()=>{}, consume:async(_,callback)=>{receive=callback}, sendToQueue:()=>events.push('publish'), waitForConfirms:async()=>{events.push('confirm'); if(confirmationFails)throw new Error('offline')}, ack:()=>events.push('ack'), nack:()=>events.push('nack') })
 const connection=new EventEmitter()
 Object.assign(connection,{createConfirmChannel:async()=>channel,createChannel:async()=>channel,close:async()=>connection.emit('close')})
 const pool={end:async()=>{},query:async(sql)=>{
  if(sql.includes('FROM pg_roles'))return {rows:[{unsafe:false}]}
  if(sql.includes('SELECT slug'))return {rows:[{slug:'default'}]}
  if(sql.startsWith('SELECT id AS id'))return {rows:[{id:event}]}
  if(sql.includes("SET state='queued'"))events.push('queued')
  if(sql.includes('cryol_process_event')){events.push('process');if(processingFails)throw new Error('database');return{rows:[{completed:true}]}}
  if(sql.includes('attempts=attempts+1')){events.push('persist-retry');return{rows:[{state:'pending'}]}}
  return{rows:[]}
 }}
 return {events,options:{instanceID,organization,rabbitURL:'amqp://localhost',databaseURL:'unused',autoStart:false,poolFactory:()=>pool,connect:async()=>connection},deliver:async()=>{receive({content:Buffer.from(JSON.stringify({type:'domain',outboxID:event}))});await new Promise(resolve=>setImmediate(resolve))}}
}
test('publisher confirmations precede queued state and database processing precedes acknowledgement',async()=>{
 const f=fixture();const worker=await createRabbitWorker(f.options)
 try{await worker.tick();assert.deepEqual(f.events,['publish','confirm','queued']);await f.deliver();assert.deepEqual(f.events.slice(-2),['process','ack'])}finally{await worker.close()}
})
test('failed broker confirmation leaves the durable outbox available for redelivery',async()=>{
 const f=fixture({confirmationFails:true});const worker=await createRabbitWorker(f.options)
 try{await worker.tick();assert.deepEqual(f.events,['publish','confirm']);assert.equal(worker.isReady(),false)}finally{await worker.close()}
})
test('processing failure persists a delayed database retry before acknowledging delivery',async()=>{
 const f=fixture({processingFails:true});const worker=await createRabbitWorker(f.options)
 try{await worker.tick();await f.deliver();assert.deepEqual(f.events.slice(-3),['process','persist-retry','ack'])}finally{await worker.close()}
})
test('remote broker connections require TLS',async()=>{
 await assert.rejects(createRabbitWorker({instanceID,organization,rabbitURL:'amqp://broker.example',poolFactory:()=>{throw new Error('must not open database')}}),/RABBITMQ_TLS_REQUIRED/)
})
