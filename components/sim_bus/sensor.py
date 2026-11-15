import esphome.codegen as cg
from esphome.components import sensor
import esphome.config_validation as cv

from . import CHILD_SCHEMA, register_child, sim_bus_ns

CONF_MODE = "mode"
MODE_WINDOW_MEAN = "window_mean"
MODE_LATEST = "latest"
MODE_COUNT = "count"
CONF_PPR = "ppr"

SimSensor = sim_bus_ns.class_("SimSensor", sensor.Sensor, cg.PollingComponent)
SimValueSensor = sim_bus_ns.class_("SimValueSensor", sensor.Sensor, cg.Component)
SimCountSensor = sim_bus_ns.class_("SimCountSensor", sensor.Sensor, cg.Component)

# The simulator pushes values. window_mean (the default, for RPM) publishes the time-weighted mean
# every update_interval, like a tach counted per second. latest (temperature, humidity) is
# push-only: every received value is published as it is, never averaged, and update_interval is not
# accepted. count integrates the pushed rate into a cumulative pulse count for a firmware that counts
# tach pulses itself (the host twin of the measuring firmware, plan 07-10): it publishes nothing by
# itself and is read through total(), so it is normally `internal: true`. It listens to the same
# portN.rpm channel as the window_mean sensor of that port, which is why check_unique_channels
# (__init__.py) lets it share a channel.
CONFIG_SCHEMA = cv.typed_schema(
    {
        MODE_WINDOW_MEAN: sensor.sensor_schema(SimSensor, accuracy_decimals=0)
        .extend(CHILD_SCHEMA)
        .extend(cv.polling_component_schema("1s")),
        MODE_LATEST: sensor.sensor_schema(SimValueSensor)
        .extend(CHILD_SCHEMA)
        .extend(cv.COMPONENT_SCHEMA),
        MODE_COUNT: sensor.sensor_schema(SimCountSensor, accuracy_decimals=0)
        .extend(CHILD_SCHEMA)
        .extend(cv.COMPONENT_SCHEMA)
        .extend({cv.Optional(CONF_PPR, default=2): cv.int_range(1, 8)}),
    },
    lower=True,
    key=CONF_MODE,
    default_type=MODE_WINDOW_MEAN,
)


async def to_code(config):
    var = await sensor.new_sensor(config)
    await cg.register_component(var, config)
    await register_child(var, config)
    if config.get(CONF_MODE) == MODE_COUNT:
        cg.add(var.set_ppr(config[CONF_PPR]))
