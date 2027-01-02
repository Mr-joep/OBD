# What is new

Every release needs a part here, with the version as its title. The app and the website show this text, so write it for users.

## 0.6.0

- Recordings of live values are easier to read in Excel: every value now has its **own column**, with one row for each moment. Older recordings still open in the app
- Numbers no longer have zeros at the end that mean nothing, on the screen and in recordings: 47.9 instead of 47.900000000000006
- The table with live values stays still while the numbers change
- Works with more **cheap copies of the ELM327**: some hang when the app asks for several values at once, or lose part of a long reply ("part of the reply is missing"). The app now notices this and asks in another way. Connecting then takes longer
- **Scan car** now gets more through such a copy: when it gets stuck halfway, the app restarts it and goes on. Some copies still find only the engine
- New in Settings: **Reading speed**, to always read slowly or always fast instead of letting the app choose
- The app recognises the SEAT Mii

## 0.5.0

- **Look up codes** now also tells what many of the numbers of Volkswagen, Audi, Skoda, SEAT and Cupra mean, such as 2153 of the distance radar. The list will grow
- Look up codes now also works for SEAT and Cupra
- The warning with knock retard is clearer: we are not sure yet what these values mean

## 0.4.0

Extra values for more makes. They come from public lists, so they say "not confirmed" until we have seen them on a real car. You only see what your car answers.

- **Hyundai** and **Kia**: tyre pressure and temperature, oil, gearbox, boost, wheel speeds, and cabin and outside temperature
- **Hyundai** and **Kia** hybrids: charge, power, temperature and health of the big battery
- **Toyota** and **Lexus**: wheel speeds, fuel in litres, battery, cabin and outside temperature
- **Renault** and **Dacia**: oil, coolant, boost, torque, air conditioning and alternator
- **Nissan**: tyre pressure, oil and outside temperature
- The mileage of Hyundai, Kia and European Nissans goes into the Garage by itself
- The app recognises more cars by their VIN

Do you have one of these cars? Send us a scan, so that we can confirm the values.

## 0.3.0

- See **when a fault happened**, and at which mileage. For Volkswagen, Audi, Skoda, SEAT and Cupra, and only where the control unit tells it
- The **mileage** of these cars goes into the Garage by itself when you read the fault codes. Also for newer cars of other makes that tell it
- Fault codes of ABS, dashboard and other control units of these cars now have the same number as in VCDS. Version 0.2.0 showed a wrong code for them. The app does not know their meaning yet
- More control units give their fault codes, such as airbag, brakes and distance radar: the app now waits long enough for slow ones
- New values for Volkswagen, Audi, Skoda, SEAT and Cupra: battery, wheel speeds, and temperatures of the dashboard and the climate control
- **Clear fault codes** of the brakes and other control units of these cars too, also while the engine idles. Never of the airbag
- Clearing needs 11.4 V instead of 12 V
- **Service** of these cars: on the page Fault codes you see when the inspection and oil change are due. Also as live values. You can **reset** it there when the work is done, and put the old values back. Not every dashboard allows that. In Settings you can choose the workshop number that some cars ask for; those need an ELM327
- Fuel pressure is right on more engines. "Coolant at radiator outlet" is now called "Coolant temperature, requested", because it is not a measurement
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
