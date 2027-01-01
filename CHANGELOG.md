# What is new

Every release needs a part here, with the version as its title. The app and the website show this text, so write it for users.

## 0.3.0

- See **when a fault happened**, and at which mileage. For Volkswagen, Audi, Skoda, SEAT and Cupra, and only where the control unit tells it
- The **mileage** of these cars goes into the Garage by itself when you read the fault codes. Also for newer cars of other makes that tell it
- Fault codes of ABS, dashboard and other control units of these cars now have the same number as in VCDS. Version 0.2.0 showed a wrong code for them. The app does not know their meaning yet
- More control units of these cars give their fault codes, such as the distance radar
- New values for Volkswagen, Audi, Skoda, SEAT and Cupra: battery, wheel speeds, and temperatures of the dashboard and the climate control
- Extra values for **Ford** and **Mazda**, such as tyre pressure, battery, oil and gearbox temperature
- These new values come from public lists. Most say "not confirmed" until we have seen them on a real car. You only see what your car answers
- A scan now also saves why a control unit gives no fault codes, and tries more ways to read them. That helps us to support more control units

## 0.2.0

- **Look up codes** gets the meaning of fault codes from the website. You must be logged in, and can look up 100 different codes a day. The app remembers them on your laptop, so you never have to look up the same code twice
- The app no longer has descriptions built in

## 0.1.0

The first release.

- Live values with graphs, for every car with OBD2. Extra values for Volkswagen Group, Peugeot, Citroën, newer Opel, and Honda hybrids
- Fault codes of the engine, and for many makes also of ABS, airbag and other control units
- Clearing the fault codes of the engine, after a backup. Only tested with simulated cars so far
- Driving screen with large values and alarms
- Recordings to look back at a drive
- Garage with the history of your cars, with or without an account
- Scan of a car, to help us support it better
