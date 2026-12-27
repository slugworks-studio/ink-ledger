#!/bin/bash
# Stands in for the print engine of ippeveprinter (its -c option): it reports
# what is in $INK_DIR/level and a jam when $INK_DIR/jam exists.
N=$(cat "$INK_DIR/level" 2>/dev/null || echo 75)
echo "ATTR: printer-supply=\"index=1;class=receptacleThatIsFilled;type=wasteToner;unit=percent;maxcapacity=100;level=25;colorantname=unknown;\",\"index=2;class=supplyThatIsConsumed;type=toner;unit=percent;maxcapacity=100;level=$N;colorantname=black;\"" >&2
if [ -f "$INK_DIR/jam" ]; then echo "STATE: +media-jam" >&2; else echo "STATE: -media-jam" >&2; fi
cat "$1" > /dev/null
